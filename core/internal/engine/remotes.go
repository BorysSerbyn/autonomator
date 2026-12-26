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
	out := []runstatus.Remote{}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.remote())
	}
	return out, nil
}

func (c *Client) Remotes() ([]runstatus.Remote, error) {
	return answered[[]runstatus.Remote](c, &remotesListed{})
}

func (c *Client) RemoteNames() ([]string, error) {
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
	i := slices.IndexFunc(remotes, func(r runstatus.Remote) bool { return r.Name == name })
	if i < 0 {
		return remote.Address{}, fmt.Errorf("no remote %q", name)
	}
	return addressOf(remotes[i])
}

func addressOf(r runstatus.Remote) (remote.Address, error) {
	if r.Destination == "" {
		return remote.Address{}, fmt.Errorf("%s: %s", r.Name, r.Problem)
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
	names, err := c.RemoteNames()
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
	checked := checkRemote(ctx, name, at, otherApps)
	if checked.State != runstatus.RemoteConnected {
		why := checked.Problem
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

func (c *Client) RemoveRemote(name string) error { return c.asks(&remoteRemoved{Name: name}) }

type remoteSet struct {
	Name    string
	At      remote.Address
	Replace bool
}

func (a *App) setRemoteHere(ctx context.Context, c *remoteSet) error {
	_ = a.graph.settle(ctx)
	return a.writesItsFile(ctx, Remotes, c.Name, c.Replace, func() error { return remote.Write(a.Layout.Remotes(), c.Name, c.At) })
}

type remoteRemoved struct {
	Name string
}

func (a *App) removeRemoteHere(ctx context.Context, c *remoteRemoved) error {
	_, err := a.removesItsFile(ctx, Remotes, c.Name, func(g *graph) error {
		if g.fromFileAt(Remotes, c.Name) == nil {
			return fmt.Errorf("no remote %q", c.Name)
		}
		return nil
	})
	return err
}

type checkedRemote struct {
	runstatus.Remote
	executable string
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
	for _, r := range remotes {
		if name != "" && r.Name != name {
			continue
		}
		if at, err := addressOf(r); err == nil {
			is := r.Description
			r = checkRemote(ctx, r.Name, at, otherApps).Remote
			r.Description = is
		}
		out.Remotes = append(out.Remotes, r)
	}
	if name != "" && len(out.Remotes) == 0 {
		return out, fmt.Errorf("no remote %q", name)
	}
	return out, nil
}

const remoteStatusWait = 30 * time.Second

func checkRemote(ctx context.Context, name string, r remote.Address, otherApps bool) checkedRemote {
	info := runstatus.Remote{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteConnected}
	session, err := remote.Dial(ctx, RemoteTransport(r, false), otherApps)
	var incompatible *serve.IncompatibleError
	switch {
	case errors.As(err, &incompatible):
		info.State, info.App, info.Version, info.Problem = runstatus.RemoteIncompatible, otherApp(*incompatible.Theirs), incompatible.Theirs.Version, err.Error()
		return checkedRemote{Remote: info}
	case err != nil:
		info.State, info.Problem = runstatus.RemoteUnreachable, err.Error()
		return checkedRemote{Remote: info}
	}
	defer func() { _ = session.Close() }()
	info.App, info.Version = otherApp(session.Hello), session.Hello.Version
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
			return checkedRemote{Remote: info, executable: session.Hello.Executable}
		}
	}
	info.State, info.Problem = runstatus.RemoteUnreachable, cmp.Or(session.Err(), wait.Err(), errors.New("it closed the session")).Error()
	return checkedRemote{Remote: info, executable: session.Hello.Executable}
}

func (a *App) ChangeFollowed(f Followed, notes ...notifications.Standing) error {
	return a.graph.loop.apply(&followedRead{Followed: f, Notes: notes})
}

type followedRead struct {
	Followed Followed
	Notes    []notifications.Standing
}

func (c *followedRead) apply(g *graph) (effect, error) {
	n := g.remoteNode(c.Followed.Name)
	if n == nil {
		return effect{}, errors.New("no remote " + c.Followed.Name)
	}
	n.change(func(st *remoteState) {
		st.followed, st.notes = c.Followed, notifications.File{Notifications: c.Notes}
	})
	return changed(n), nil
}

func (x *remoteSet) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.setRemoteHere(ctx, x)
}

func (x *remoteRemoved) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.removeRemoteHere(ctx, x)
}
