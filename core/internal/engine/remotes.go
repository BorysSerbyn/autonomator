package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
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

type RemoteCache struct {
	runstatus.Remote
	Hello  *serve.Hello               `json:"hello,omitempty"`
	Status *runstatus.Status          `json:"status,omitempty"`
	Rows   map[string]json.RawMessage `json:"rows,omitempty"`
}

type RemoteAdded struct {
	runstatus.Remote
	AuthorizedKeys string `json:"authorizedKeys"`
}

type RemotesCheck struct {
	Remotes      []runstatus.Remote `json:"remotes"`
	AgentProblem string             `json:"agentProblem,omitempty"`
}

func (a *App) Remotes() []runstatus.Remote {
	out := []runstatus.Remote{}
	for _, name := range a.RemoteNames() {
		r := a.RemoteCache(name).Remote
		r.Destination, r.Command = a.Config.Remotes[name].Destination, a.Config.Remotes[name].Command
		out = append(out, r)
	}
	return out
}

func (a *App) RemoteCache(name string) RemoteCache {
	var c RemoteCache
	b, err := os.ReadFile(a.Layout.RemoteCache(name))
	if err != nil || json.Unmarshal(b, &c) != nil || c.State == "" {
		return RemoteCache{Remote: runstatus.Remote{Name: name, State: runstatus.RemoteUnknown}}
	}
	c.Name = name
	return c
}

func (c RemoteCache) ReadOnly() bool { return c.Hello != nil && c.Hello.ReadOnlyKey }

func (a *App) RemoteCaches(list string) []RemoteCache {
	out := []RemoteCache{}
	for _, name := range a.RemoteNames() {
		if c := a.RemoteCache(name); c.Rows[list] != nil {
			out = append(out, c)
		}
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
	res, err := c.Do(ctx, "status", nil)
	switch {
	case err != nil:
		info.State, info.Problem = runstatus.RemoteUnreachable, err.Error()
	case res.Err() != nil:
		info.Problem = "its status failed: " + res.Err().Error()
	case !c.Hello.SchedulerAlive:
		info.Problem = "its scheduler isn't running"
	}
	return checkedRemote{Remote: info, executable: c.Hello.Executable}
}

func (a *App) remoteFindings(ctx context.Context, remotes []runstatus.Remote) []Finding {
	var out []Finding
	for _, r := range remotes {
		cfg, ok := a.Config.Remotes[r.Name]
		if !ok {
			continue
		}
		r.Destination = cfg.Destination
		f := Finding{Area: "remote", Subject: r.Name, Problem: runstatus.Problem{Text: r.Problem}}
		down := runstatus.RemoteDown(r, time.Now())
		switch {
		case !down.IsZero():
			f.Text, f.Says, f.FixSays = "", down, runstatus.RemoteFix(r)
			if r.Problem != "" {
				f.Says = said.T(down, ": "+r.Problem)
			}
			if agent := a.AgentProblem(); agent != "" && r.State == runstatus.RemoteUnreachable {
				f.FixSays = said.T(agent+"; ", f.FixSays)
			}
			out = append(out, f)
			continue
		case r.Problem != "":
			f.Warning = true
			out = append(out, f)
		}
		out = append(out, remoteDoctor(ctx, r, cfg, a.remoteOtherApps())...)
	}
	return out
}

func remoteDoctor(ctx context.Context, r runstatus.Remote, cfg config.RemoteCore, otherApps bool) []Finding {
	var theirs DoctorFacts
	res, err := remote.Once(ctx, RemoteTransport(cfg, false), otherApps, "doctor", nil)
	if err != nil || json.Unmarshal(res.Output, &theirs) != nil {
		theirs.Findings = nil
		for _, why := range r.Reasons {
			theirs.Findings = append(theirs.Findings, Finding{Area: "remote", Subject: cmp.Or(why.Hook, why.Stream),
				Problem: runstatus.Problem{Text: why.Text, Says: why.Says}, Warning: why.Health != runstatus.HealthError})
		}
	}
	out := make([]Finding, 0, len(theirs.Findings))
	for _, f := range theirs.Findings {
		subject := r.Name
		if f.Subject != "" {
			subject += ":" + serve.Printable(f.Subject)
		}
		fix := said.T("on " + r.Name)
		if f.Fix != "" {
			fix = said.T("on " + r.Name + ": " + serve.Printable(f.Fix))
		}
		out = append(out, Finding{Area: serve.Printable(f.Area), Subject: subject, Problem: runstatus.Problem{Text: serve.Printable(f.Text), FixSays: fix}, Warning: f.Warning})
	}
	return out
}
