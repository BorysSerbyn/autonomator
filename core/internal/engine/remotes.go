package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"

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

func (a *App) remoteOtherApps() bool {
	return a.Settings().Bool(OtherAppsSetting)
}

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
	Remotes      []runstatus.Remote `json:"remotes"`
	AgentProblem string             `json:"agentProblem,omitempty"`
}

type followedAsked struct{}

func (*followedAsked) answer(_ context.Context, g *graph) (any, error) {
	out := []Followed{}
	for _, n := range installed[*remoteNode](g) {
		out = append(out, n.followed())
	}
	return out, nil
}

func (a *App) Followed() []Followed {
	all, _ := answered[[]Followed](a, &followedAsked{})
	return all
}

func (a *App) FollowedOne(name string) Followed {
	for _, f := range a.Followed() {
		if f.Name == name {
			return f
		}
	}
	return Followed{Remote: runstatus.Remote{Name: name, State: runstatus.RemoteUnknown}}
}

func (a *App) Remotes() []runstatus.Remote {
	out := []runstatus.Remote{}
	defs := a.remotes()
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		r := a.FollowedOne(name).Remote
		r.Destination, r.Command = defs[name].Destination, defs[name].Command
		out = append(out, r)
	}
	return out
}

func (a *App) RemoteCommand(name string) (string, bool) {
	r, ok := a.remotes()[name]
	return r.Command, ok
}

func (a *App) OnRemote(ctx context.Context, name, command string, args map[string]any) (serve.Response, error) {
	r, ok := a.remotes()[name]
	if !ok {
		return serve.Response{}, fmt.Errorf("no remote %q", name)
	}
	res, err := remote.Once(ctx, RemoteTransport(r, false), a.remoteOtherApps(), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (a *App) OnRemoteEach(ctx context.Context, name, command string, args []map[string]any) ([]serve.Response, error) {
	r, ok := a.remotes()[name]
	if !ok {
		return nil, fmt.Errorf("no remote %q", name)
	}
	res, err := remote.Each(ctx, RemoteTransport(r, false), a.remoteOtherApps(), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

func (a *App) AddRemote(ctx context.Context, name, destination, command string, replace bool) (RemoteAdded, error) {
	if _, ok := a.remotes()[name]; ok && !replace {
		return RemoteAdded{}, fmt.Errorf("%s is already a remote: --replace replaces it, or remove it first", name)
	}
	if command == "" {
		command = product.Command
	}
	r := config.RemoteCore{Destination: destination, Command: command}
	if err := config.ValidateRemote(name, r); err != nil {
		return RemoteAdded{}, err
	}
	checked := a.checkRemote(ctx, name, r)
	if checked.State != runstatus.RemoteConnected {
		why := checked.Problem
		if !strings.ContainsAny(command, `/\`) && checked.State == runstatus.RemoteUnreachable {
			why += fmt.Sprintf(". If %s isn't on the PATH an SSH session gets there, give its path: --command ~/.local/bin/%s", command, product.Command)
		}
		return RemoteAdded{}, fmt.Errorf("%s: %s", name, why)
	}
	if err := a.change(&remoteSet{Name: name, Remote: r}); err != nil {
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

func (a *App) RemoveRemote(name string) error { return a.change(&remoteRemoved{Name: name}) }

type remoteSet struct {
	configChange
	Name   string
	Remote config.RemoteCore
}

func (c *remoteSet) apply(g *graph) error {
	return g.app.configWritten(func() error { return config.SetRemote(g.app.Layout.Config(), c.Name, c.Remote) })
}

type remoteRemoved struct {
	configChange
	Name string
}

func (c *remoteRemoved) apply(g *graph) error {
	return g.app.configWritten(func() error {
		removed, err := config.RemoveRemote(g.app.Layout.Config(), c.Name)
		if err == nil && !removed {
			err = fmt.Errorf("no remote %q", c.Name)
		}
		return err
	})
}

type checkedRemote struct {
	runstatus.Remote
	executable string
}

func (a *App) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []runstatus.Remote{}}
	for _, f := range a.Followed() {
		out.AgentProblem = cmp.Or(out.AgentProblem, f.Agent)
	}
	defs, names := a.remotes(), []string{name}
	if name == "" {
		names = slices.Sorted(maps.Keys(defs))
	} else if _, ok := defs[name]; !ok {
		return out, fmt.Errorf("no remote %q", name)
	}
	for _, n := range names {
		out.Remotes = append(out.Remotes, a.checkRemote(ctx, n, defs[n]).Remote)
	}
	return out, nil
}

const remoteStatusWait = 30 * time.Second

func (a *App) checkRemote(ctx context.Context, name string, r config.RemoteCore) checkedRemote {
	info := runstatus.Remote{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteConnected}
	c, err := remote.Dial(ctx, RemoteTransport(r, false), a.remoteOtherApps())
	var incompatible *serve.IncompatibleError
	switch {
	case errors.As(err, &incompatible):
		info.State, info.App, info.Version, info.Problem = runstatus.RemoteIncompatible, otherApp(*incompatible.Theirs), incompatible.Theirs.Version, err.Error()
		return checkedRemote{Remote: info}
	case err != nil:
		info.State, info.Problem = runstatus.RemoteUnreachable, err.Error()
		return checkedRemote{Remote: info}
	}
	defer func() { _ = c.Close() }()
	info.App, info.Version = otherApp(c.Hello), c.Hello.Version
	wait, cancel := context.WithTimeout(ctx, remoteStatusWait)
	defer cancel()
	for heard := true; heard; {
		var m remote.Message
		select {
		case m, heard = <-c.Events():
		case <-wait.Done():
			heard = false
		}
		if m.Type == "status" {
			return checkedRemote{Remote: info, executable: c.Hello.Executable}
		}
	}
	info.State, info.Problem = runstatus.RemoteUnreachable, cmp.Or(c.Err(), wait.Err(), errors.New("it closed the session")).Error()
	return checkedRemote{Remote: info, executable: c.Hello.Executable}
}

func (a *App) ChangeFollowed(f Followed, notes ...notifications.Notification) error {
	return a.graph.loop.apply(&followedRead{Followed: f, Notes: notes})
}

type followedRead struct {
	Followed Followed
	Notes    []notifications.Notification
}

func (c *followedRead) changed(g *graph) []statustree.Node {
	if n := g.remoteNode(c.Followed.Name); n != nil {
		return []statustree.Node{n}
	}
	return nil
}

func (c *followedRead) apply(g *graph) error {
	n := g.remoteNode(c.Followed.Name)
	if n == nil {
		return errors.New("no remote " + c.Followed.Name)
	}
	n.change(func(st *remoteState) { st.followed, st.notes = c.Followed, notifications.File{Notifications: c.Notes} })
	return nil
}

func (a *App) RemoteNames() []string { return slices.Sorted(maps.Keys(a.remotes())) }
