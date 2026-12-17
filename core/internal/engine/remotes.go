package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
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
	vals, err := a.Settings()
	return err != nil || vals.Bool(OtherAppsSetting)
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
	for _, n := range g.remoteNodes() {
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
	for _, name := range a.RemoteNames() {
		r := a.FollowedOne(name).Remote
		r.Destination, r.Command = a.Config.Remotes[name].Destination, a.Config.Remotes[name].Command
		out = append(out, r)
	}
	return out
}

func (a *App) RemoteNames() []string { return slices.Sorted(maps.Keys(a.Config.Remotes)) }

func (a *App) RemoteCommand(name string) (string, bool) {
	r, ok := a.Config.Remotes[name]
	return r.Command, ok
}

func (a *App) OnRemote(ctx context.Context, name, command string, args map[string]any) (serve.Response, error) {
	r, ok := a.Config.Remotes[name]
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
	r, ok := a.Config.Remotes[name]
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
	if _, ok := a.Config.Remotes[name]; ok && !replace {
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
	if err := config.SetRemote(a.Layout.Config(), name, r); err != nil {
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

func (a *App) RemoveRemote(name string) error {
	removed, err := config.RemoveRemote(a.Layout.Config(), name)
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("no remote %q", name)
	}
	return nil
}

type checkedRemote struct {
	runstatus.Remote
	executable string
}

func (a *App) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []runstatus.Remote{}, AgentProblem: a.AgentProblem()}
	names := []string{name}
	if name == "" {
		names = a.RemoteNames()
	} else if _, ok := a.Config.Remotes[name]; !ok {
		return out, fmt.Errorf("no remote %q", name)
	}
	for _, n := range names {
		out.Remotes = append(out.Remotes, a.checkRemote(ctx, n, a.Config.Remotes[n]).Remote)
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

func recordAgentProblem(l Layout) string {
	path := l.SSHAgentProblem()
	if p := remote.AgentProblem(); p != "" {
		p = "in the daemon, " + p
		if err := atomicfile.Write(path, []byte(p)); err != nil {
			logf("ssh agent: %v", err)
		}
		return p
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		logf("ssh agent: %v", err)
	}
	return ""
}

func (a *App) AgentProblem() string {
	b, _ := os.ReadFile(a.Layout.SSHAgentProblem())
	return string(b)
}

func (a *App) ChangeFollowed(f Followed, notes ...notifications.Notification) error {
	return a.own(func(g *graph) error {
		n := g.remoteNode(f.Name)
		if n == nil {
			return errors.New("no remote " + f.Name)
		}
		n.change(func(st *remoteState) { st.followed, st.notes = f, notifications.File{Notifications: notes} })
		return nil
	})
}
