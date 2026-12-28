package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var RemoteTransport = func(r remote.Address, readOnly bool) serve.Transport {
	return serve.SSH("ssh", r.Destination, r.Command, readOnly)
}

const OtherAppsSetting = "remotes.other-apps"

func otherApp(h serve.Hello) string {
	if h.BundleID == product.BundleID() {
		return ""
	}
	return h.App
}

type RemoteAdded struct {
	runstatus.Remote
	AuthorizedKeys string `json:"authorizedKeys"`
}

type RemotesCheck struct {
	Remotes []runstatus.Remote `json:"remotes"`
}

type followedAsked struct{}

func (*followedAsked) answer(_ context.Context, g *graph) (any, error) {
	out := []Followed{}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.followed())
	}
	return out, nil
}

func (c *Client) Followed() ([]Followed, error) { return answered[[]Followed](c, &followedAsked{}) }

func (c *Client) FollowedOne(name string) Followed {
	all, _ := c.Followed()
	for _, f := range all {
		if f.Name == name {
			return f
		}
	}
	return Followed{Remote: runstatus.Remote{Name: name, State: runstatus.RemoteUnknown}}
}

type remotesListed struct{}

func (*remotesListed) answer(_ context.Context, g *graph) (any, error) {
	is, err := outputNow(g, g.theApp().remotes)
	if err != nil {
		return nil, err
	}
	return is.Is, nil
}

func (n *appNode) listsRemotes(g *graph) {
	n.remotes = g.evaluator(n, "the remotes", evaluating.Of2(alongLines(&n.lines, (*remoteNode).listed), g.today(), asOf[[]runstatus.Remote]))
	g.letsFollow(askRemotes, n, n.remotes, allOfIt)
}

func (c *Client) WatchRemotes(ctx context.Context, each func(AsOf[[]runstatus.Remote], error)) {
	followAll(ctx, c, askRemotes, each)
}

func (c *Client) Remotes() ([]runstatus.Remote, error) {
	return answered[[]runstatus.Remote](c, &remotesListed{})
}

func (c *Client) remoteNames() ([]string, error) {
	remotes, err := c.Remotes()
	out := make([]string, len(remotes))
	for i, r := range remotes {
		out[i] = r.Name
	}
	return out, err
}

func (c *Client) remoteAt(name string) (remote.Address, error) {
	remotes, err := c.Remotes()
	if err != nil {
		return remote.Address{}, err
	}
	if remotes, err = named(remotes, name); err != nil {
		return remote.Address{}, err
	}
	return addressOf(remotes[0])
}

func named(remotes []runstatus.Remote, name string) ([]runstatus.Remote, error) {
	i := slices.IndexFunc(remotes, func(r runstatus.Remote) bool { return r.Name == name })
	if i < 0 {
		return nil, Remotes.missing(nil, name, nil)
	}
	return remotes[i : i+1], nil
}

func addressOf(r runstatus.Remote) (remote.Address, error) {
	if r.Destination == "" && len(r.Problems) > 0 {
		return remote.Address{}, errors.New(r.Problems[0].Text)
	}
	if r.Destination == "" {
		return remote.Address{}, errors.New("the remote " + r.Name + " isn't read yet")
	}
	return remote.Address{Destination: r.Destination, Command: r.Command}, nil
}

func (c *Client) RemoteCommand(name string) (string, error) {
	at, err := c.remoteAt(name)
	return at.Command, err
}

func (c *Client) OnRemote(ctx context.Context, name, command string, args map[string]any) (serve.Response, error) {
	at, otherApps, err := c.toReach(name)
	if err != nil {
		return serve.Response{}, err
	}
	res, err := remote.Once(ctx, RemoteTransport(at, false), otherApps, command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (c *Client) OnRemoteEach(ctx context.Context, name, command string, args []map[string]any) ([]serve.Response, error) {
	at, otherApps, err := c.toReach(name)
	if err != nil {
		return nil, err
	}
	res, err := remote.Each(ctx, RemoteTransport(at, false), otherApps, command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (c *Client) toReach(name string) (at remote.Address, otherApps bool, err error) {
	if at, err = c.remoteAt(name); err != nil {
		return at, false, err
	}
	otherApps, err = c.otherApps()
	return at, otherApps, err
}

func (c *Client) otherApps() (bool, error) {
	cfg, err := c.configured()
	return cfg.Settings.Bool(OtherAppsSetting), err
}

func (c *Client) AddRemote(ctx context.Context, name, destination, command string, replace bool) (RemoteAdded, error) {
	names, err := c.remoteNames()
	if err != nil {
		return RemoteAdded{}, err
	}
	if slices.Contains(names, name) && !replace {
		return RemoteAdded{}, fmt.Errorf("%s is already a remote: --replace replaces it, or remove it first", name)
	}
	at := remote.Address{Destination: destination, Command: cmp.Or(command, product.Command)}
	if err := remote.Validate(name, at); err != nil {
		return RemoteAdded{}, err
	}
	otherApps, err := c.otherApps()
	if err != nil {
		return RemoteAdded{}, err
	}
	checked := checkRemote(ctx, runstatus.Remote{Name: name}, at, otherApps)
	if checked.State != runstatus.RemoteConnected {
		why := checked.failure
		if !strings.ContainsAny(at.Command, `/\`) && checked.State == runstatus.RemoteUnreachable {
			why += fmt.Sprintf(". If %s isn't on the PATH an SSH session gets there, give its path: --command ~/.local/bin/%s", at.Command, product.Command)
		}
		return RemoteAdded{}, fmt.Errorf("%s: %s", name, why)
	}
	if err := c.asks(&remoteSet{Name: name, At: at, Replace: replace}); err != nil {
		return RemoteAdded{}, err
	}
	return RemoteAdded{Remote: checked.Remote, AuthorizedKeys: authorizedKeys(checked.executable, at.Command)}, nil
}

func authorizedKeys(executable, command string) string {
	if !strings.HasPrefix(executable, "/") {
		executable = command
	}
	return `restrict,command="` + strings.ReplaceAll(serve.ShellWord(executable)+" serve", `"`, `\"`) + `"`
}

type remoteSet struct {
	Name    string
	At      remote.Address
	Replace bool
}

func (a *App) setRemoteHere(ctx context.Context, c *remoteSet) error {
	_ = a.graph.settle(ctx)
	return a.writesItsFile(ctx, Remotes, c.Name, c.Replace, func() error { return remote.Write(a.Layout.Remotes(), c.Name, c.At) })
}

type checkedRemote struct {
	runstatus.Remote
	failure, executable string
}

func (c *Client) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []runstatus.Remote{}}
	remotes, err := c.Remotes()
	if err != nil {
		return out, err
	}
	otherApps, err := c.otherApps()
	if err != nil {
		return out, err
	}
	if name != "" {
		if remotes, err = named(remotes, name); err != nil {
			return out, err
		}
	}
	for _, r := range remotes {
		if at, err := addressOf(r); err == nil {
			r = checkRemote(ctx, r, at, otherApps).Remote
		}
		out.Remotes = append(out.Remotes, r)
	}
	return out, nil
}

const remoteStatusWait = 30 * time.Second

func checkRemote(ctx context.Context, was runstatus.Remote, at remote.Address, otherApps bool) checkedRemote {
	is := checkedRemote{Remote: runstatus.Remote{Name: was.Name, Description: was.Description, Destination: at.Destination, Command: at.Command, Since: was.Since}}
	theirs, err := is.answers(ctx, at, otherApps)
	if is.State != was.State {
		is.Since = time.Now()
	}
	if err != nil {
		is.failure = err.Error()
		is.Problems = problem.Reasons([]problem.Problem{remoteDown(is.Remote, is.failure, false, time.Now())})
	} else {
		is.Problems = runstatus.OnRemoteAll(is.Name, theirs.Reaching())
	}
	return is
}

func (is *checkedRemote) answers(ctx context.Context, at remote.Address, otherApps bool) (*runstatus.Status, error) {
	is.State = runstatus.RemoteUnreachable
	session, err := remote.Dial(ctx, RemoteTransport(at, false), otherApps)
	if incompatible, ok := errors.AsType[*serve.IncompatibleError](err); ok {
		is.State, is.App, is.Version = runstatus.RemoteIncompatible, otherApp(*incompatible.Theirs), incompatible.Theirs.Version
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = session.Close() }()
	is.App, is.Version, is.executable = otherApp(session.Hello), session.Hello.Version, session.Hello.Executable
	wait, cancel := context.WithTimeout(ctx, remoteStatusWait)
	defer cancel()
	for heard := true; heard; {
		var m remote.Message
		select {
		case m, heard = <-session.Events():
		case <-wait.Done():
			heard = false
		}
		if m.Type == "status" {
			is.State = runstatus.RemoteConnected
			return m.Status, nil
		}
	}
	return nil, cmp.Or(session.Err(), wait.Err(), errors.New("it closed the session"))
}

func (a *App) ChangeFollowed(f Followed, notes ...notifications.Standing) error {
	return a.graph.writer.apply(&followedRead{Followed: f, Notes: notes})
}

type followedRead struct {
	Followed Followed
	Notes    []notifications.Standing
}

func (c *followedRead) apply(g *graph) error {
	n := g.remoteNode(c.Followed.Name)
	if n == nil {
		return Remotes.missing(g.app, c.Followed.Name, nil)
	}
	n.change(func(st *remoteState) {
		st.followed, st.notes = c.Followed, notifications.File{Notifications: c.Notes}
	})
	return nil
}

func (x *remoteSet) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.setRemoteHere(ctx, x)
}
