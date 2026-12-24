package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var RemoteTransport = func(r config.RemoteCore, readOnly bool) serve.Transport {
	return serve.SSH("ssh", r.Destination, r.Command, readOnly)
}

const OtherAppsSetting = "remotes.other-apps"

func (c configured) otherApps() bool { return c.Settings.Bool(OtherAppsSetting) }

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

func (a *App) Followed() ([]Followed, error) { return answered[[]Followed](a, &followedAsked{}) }

func (a *App) FollowedOne(name string) Followed {
	all, _ := a.Followed()
	for _, f := range all {
		if f.Name == name {
			return f
		}
	}
	return Followed{Remote: runstatus.Remote{Name: name, State: runstatus.RemoteUnknown}}
}

func (a *App) Remotes() ([]runstatus.Remote, error) {
	followed, err := a.Followed()
	out := make([]runstatus.Remote, len(followed))
	for i, f := range followed {
		out[i] = f.Remote
	}
	return out, err
}

func (a *App) RemoteCommand(name string) (string, error) {
	c, err := a.configured()
	if err != nil {
		return "", err
	}
	r, err := c.remote(name)
	return r.Command, err
}

func (a *App) OnRemote(ctx context.Context, name, command string, args map[string]any) (serve.Response, error) {
	c, r, err := a.configuredRemote(name)
	if err != nil {
		return serve.Response{}, err
	}
	res, err := remote.Once(ctx, RemoteTransport(r, false), c.otherApps(), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (a *App) OnRemoteEach(ctx context.Context, name, command string, args []map[string]any) ([]serve.Response, error) {
	c, r, err := a.configuredRemote(name)
	if err != nil {
		return nil, err
	}
	res, err := remote.Each(ctx, RemoteTransport(r, false), c.otherApps(), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (a *App) configuredRemote(name string) (configured, config.RemoteCore, error) {
	c, err := a.configured()
	if err != nil {
		return c, config.RemoteCore{}, err
	}
	r, err := c.remote(name)
	return c, r, err
}

func (a *App) AddRemote(ctx context.Context, name, destination, command string, replace bool) (RemoteAdded, error) {
	c, err := a.configured()
	if err != nil {
		return RemoteAdded{}, err
	}
	if _, ok := c.Remotes[name]; ok && !replace {
		return RemoteAdded{}, fmt.Errorf("%s is already a remote: --replace replaces it, or remove it first", name)
	}
	if command == "" {
		command = product.Command
	}
	r := config.RemoteCore{Destination: destination, Command: command}
	if err := config.ValidateRemote(name, r); err != nil {
		return RemoteAdded{}, err
	}
	checked := c.checkRemote(ctx, name, r)
	if checked.State != runstatus.RemoteConnected {
		why := checked.Problem
		if !strings.ContainsAny(command, `/\`) && checked.State == runstatus.RemoteUnreachable {
			why += fmt.Sprintf(". If %s isn't on the PATH an SSH session gets there, give its path: --command ~/.local/bin/%s", command, product.Command)
		}
		return RemoteAdded{}, fmt.Errorf("%s: %s", name, why)
	}
	if err := a.asks(&remoteSet{Name: name, Remote: r}); err != nil {
		return RemoteAdded{}, err
	}
	return RemoteAdded{Remote: checked.Remote, AuthorizedKeys: authorizedKeys(checked.executable, command)}, nil
}

func authorizedKeys(executable, command string) string {
	if !strings.HasPrefix(executable, "/") {
		executable = command
	}
	return `restrict,command="` + strings.ReplaceAll(serve.ShellWord(executable)+" serve", `"`, `\"`) + `"`
}

func (a *App) RemoveRemote(name string) error { return a.asks(&remoteRemoved{Name: name}) }

type remoteSet struct {
	Name   string
	Remote config.RemoteCore
}

func (a *App) setRemoteHere(ctx context.Context, c *remoteSet) error {
	return a.writesFile(ctx, &fileWritten{write: func() error { return config.SetRemote(a.Layout.Config(), c.Name, c.Remote) }})
}

type remoteRemoved struct {
	Name string
}

func (a *App) removeRemoteHere(ctx context.Context, c *remoteRemoved) error {
	return a.writesFile(ctx, &fileWritten{write: func() error {
		removed, err := config.RemoveRemote(a.Layout.Config(), c.Name)
		if err == nil && !removed {
			err = fmt.Errorf("no remote %q", c.Name)
		}
		return err
	}})
}

type checkedRemote struct {
	runstatus.Remote
	executable string
}

func (a *App) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []runstatus.Remote{}}
	c, err := a.configured()
	if err != nil {
		return out, err
	}
	names := []string{name}
	if name == "" {
		names = slices.Sorted(maps.Keys(c.Remotes))
	} else if _, err := c.remote(name); err != nil {
		return out, err
	}
	for _, n := range names {
		out.Remotes = append(out.Remotes, c.checkRemote(ctx, n, *c.Remotes[n]).Remote)
	}
	return out, nil
}

const remoteStatusWait = 30 * time.Second

func (c configured) checkRemote(ctx context.Context, name string, r config.RemoteCore) checkedRemote {
	info := runstatus.Remote{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteConnected}
	session, err := remote.Dial(ctx, RemoteTransport(r, false), c.otherApps())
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

func (a *App) RemoteNames() ([]string, error) {
	c, err := a.configured()
	return slices.Sorted(maps.Keys(c.Remotes)), err
}

func (x *remoteSet) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.setRemoteHere(ctx, x)
}

func (x *remoteRemoved) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.removeRemoteHere(ctx, x)
}
