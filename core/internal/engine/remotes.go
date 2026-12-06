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
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// RemoteTransport is how a remote is reached: the system's ssh.
var RemoteTransport = func(r config.RemoteCore) remote.Transport {
	return remote.SSH("ssh", r.Destination, r.Command, false)
}

// RemoteCache is what the scheduler keeps of a remote: its entry in run status, its last hello, own status and rows.
type RemoteCache struct {
	runstatus.Remote
	Hello  *remote.Hello              `json:"hello,omitempty"`
	Status *runstatus.Status          `json:"status,omitempty"`
	Rows   map[string]json.RawMessage `json:"rows,omitempty"`
}

// RemoteInfo is a remote as `remotes list` shows it.
type RemoteInfo struct {
	Name        string                `json:"name"`
	Destination string                `json:"destination"`
	Command     string                `json:"command"`
	State       runstatus.RemoteState `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible,enum=unknown"`
	Version     string                `json:"version,omitempty"`
	Since       *time.Time            `json:"since,omitempty"`
	LastSeen    *time.Time            `json:"lastSeen,omitempty"`
	Problem     string                `json:"problem,omitempty"`
}

// RemoteAdded is a remote just added, and the options that limit a key to its sessions.
type RemoteAdded struct {
	RemoteInfo
	AuthorizedKeys string `json:"authorizedKeys"`
}

// RemotesCheck is each remote as it answered now, and what keeps the scheduler's ssh from the SSH agent.
type RemotesCheck struct {
	Remotes      []RemoteInfo `json:"remotes"`
	AgentProblem string       `json:"agentProblem,omitempty"`
}

// Remotes lists the remotes, with what the scheduler last knew of each.
func (a *App) Remotes() []RemoteInfo {
	out := []RemoteInfo{}
	for name, r := range a.Config.Remotes {
		info := RemoteInfo{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteUnknown}
		if c, ok := a.remoteCache(name); ok {
			info.State, info.LastSeen, info.Problem = c.State, c.LastSeen, c.Problem
			info.Since = &c.Since
			if c.Hello != nil {
				info.Version = c.Hello.Version
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (a *App) remoteCache(name string) (RemoteCache, bool) {
	var c RemoteCache
	b, err := os.ReadFile(a.Layout.RemoteCache(name))
	return c, err == nil && json.Unmarshal(b, &c) == nil && c.State != ""
}

// RemoteView is what the scheduler last knew of a remote's session: its state, whether serve runs read-only there, and its own status.
type RemoteView struct {
	Remote   string
	State    runstatus.RemoteState
	ReadOnly bool
	Status   *runstatus.Status
}

// RemoteView is a remote's view, unknown until the scheduler has kept one.
func (a *App) RemoteView(name string) RemoteView {
	c, ok := a.remoteCache(name)
	if !ok {
		return RemoteView{Remote: name, State: runstatus.RemoteUnknown}
	}
	return c.view(name)
}

func (c RemoteCache) view(name string) RemoteView {
	return RemoteView{Remote: name, State: c.State, ReadOnly: c.Hello != nil && c.Hello.ReadOnly, Status: c.Status}
}

// RemoteRows are a remote's last rows of a list (routines, hooks or watchers), as the scheduler kept them.
type RemoteRows struct {
	RemoteView
	Rows json.RawMessage
}

// RemoteRows are each remote's last rows of a list, by remote name.
func (a *App) RemoteRows(list string) []RemoteRows {
	out := []RemoteRows{}
	for _, name := range slices.Sorted(maps.Keys(a.Config.Remotes)) {
		if c, ok := a.remoteCache(name); ok && c.Rows[list] != nil {
			out = append(out, RemoteRows{RemoteView: c.view(name), Rows: c.Rows[list]})
		}
	}
	return out
}

// OnRemote runs a command on a remote, in a session of its own.
func (a *App) OnRemote(ctx context.Context, name, command string, args map[string]any) (remote.Response, error) {
	r, ok := a.Config.Remotes[name]
	if !ok {
		return remote.Response{}, fmt.Errorf("no remote %q", name)
	}
	res, err := remote.Once(ctx, RemoteTransport(r), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

// OnRemoteEach runs a command on a remote once for each set of args, in one session (see remote.Each).
func (a *App) OnRemoteEach(ctx context.Context, name, command string, args []map[string]any) ([]remote.Response, error) {
	r, ok := a.Config.Remotes[name]
	if !ok {
		return nil, fmt.Errorf("no remote %q", name)
	}
	res, err := remote.Each(ctx, RemoteTransport(r), command, args)
	if err != nil {
		return res, fmt.Errorf("%s: %w", name, err)
	}
	return res, nil
}

// AddRemote checks a remote answers as this app, then saves it; an entry of that name is replaced only if replace.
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
	return RemoteAdded{RemoteInfo: checked.RemoteInfo, AuthorizedKeys: authorizedKeys(checked.executable, command)}, nil
}

func authorizedKeys(executable, command string) string {
	if !strings.HasPrefix(executable, "/") {
		executable = command
	}
	return `restrict,command="` + strings.ReplaceAll(remote.ShellWord(executable)+" serve", `"`, `\"`) + `"`
}

// RemoveRemote removes a remote; the scheduler then drops what it kept of it.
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
	RemoteInfo
	executable string
}

// CheckRemotes connects to each remote (or the one named) now.
func (a *App) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []RemoteInfo{}, AgentProblem: a.AgentProblem()}
	names := []string{name}
	if name == "" {
		names = names[:0]
		for _, r := range a.Remotes() {
			names = append(names, r.Name)
		}
	} else if _, ok := a.Config.Remotes[name]; !ok {
		return out, fmt.Errorf("no remote %q", name)
	}
	for _, n := range names {
		out.Remotes = append(out.Remotes, a.checkRemote(ctx, n, a.Config.Remotes[n]).RemoteInfo)
	}
	return out, nil
}

func (a *App) checkRemote(ctx context.Context, name string, r config.RemoteCore) checkedRemote {
	info := RemoteInfo{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteConnected}
	c, err := remote.Dial(ctx, RemoteTransport(r))
	var incompatible *remote.IncompatibleError
	switch {
	case errors.As(err, &incompatible):
		info.State, info.Version, info.Problem = runstatus.RemoteIncompatible, incompatible.Theirs.Version, err.Error()
		return checkedRemote{RemoteInfo: info}
	case err != nil:
		info.State, info.Problem = runstatus.RemoteUnreachable, err.Error()
		return checkedRemote{RemoteInfo: info}
	}
	defer func() { _ = c.Close() }()
	info.Version = c.Hello.Version
	res, err := c.Do(ctx, "status", nil)
	switch {
	case err != nil:
		info.State, info.Problem = runstatus.RemoteUnreachable, err.Error()
	case res.Err() != nil:
		info.Problem = "its status failed: " + res.Err().Error()
	case !c.Hello.SchedulerAlive:
		info.Problem = "its scheduler isn't running"
	}
	return checkedRemote{RemoteInfo: info, executable: c.Hello.Executable}
}

// RemoteProblem is a remote's problem: its own, or one its doctor found (Subject then <remote>:<subject>).
type RemoteProblem struct {
	Area, Subject string
	Problem
	Warning bool
}

type remoteFinding struct {
	Area    string `json:"area"`
	Subject string `json:"subject"`
	Problem string `json:"problem"`
	Fix     string `json:"fix"`
	Warning bool   `json:"warning"`
}

// RemoteProblems are the remotes' problems: those down as the scheduler last found them, and what each connected one's doctor finds.
func (a *App) RemoteProblems(ctx context.Context, remotes []runstatus.Remote) []RemoteProblem {
	out := []RemoteProblem{}
	for _, r := range remotes {
		cfg, ok := a.Config.Remotes[r.Name]
		if !ok {
			continue
		}
		p := RemoteProblem{Area: "remote", Subject: r.Name, Problem: Problem{Text: r.Problem}}
		switch {
		case r.State == runstatus.RemoteIncompatible:
			p.Fix = "update " + product.Name + " here or on " + r.Name + ", so both speak the same protocol"
		case r.State != runstatus.RemoteConnected:
			p.Text = "can't be reached: " + r.Problem
			p.Fix = "run `ssh " + cfg.Destination + "` yourself to see why, then `" + product.Command + " remotes check " + r.Name + "`"
			if agent := a.AgentProblem(); agent != "" {
				p.Fix = agent + "; " + p.Fix
			}
		case !r.SchedulerAlive:
			p.Text, p.Fix = "its scheduler isn't running", "`"+product.Command+" login-items start` on "+r.Name
		default:
			if r.Problem != "" {
				p.Warning = true
				out = append(out, p)
			}
			out = append(out, remoteDoctor(ctx, r, cfg)...)
			continue
		}
		out = append(out, p)
	}
	return out
}

func remoteDoctor(ctx context.Context, r runstatus.Remote, cfg config.RemoteCore) []RemoteProblem {
	var found []remoteFinding
	var doctor struct {
		Findings []remoteFinding `json:"findings"`
	}
	res, err := remote.Once(ctx, RemoteTransport(cfg), "doctor", nil)
	if err == nil && json.Unmarshal(res.Output, &doctor) == nil {
		found = doctor.Findings
	} else {
		for _, why := range r.Reasons {
			found = append(found, remoteFinding{Area: "remote", Subject: cmp.Or(why.Routine, why.Watcher), Problem: why.Text, Warning: why.Acknowledge})
		}
	}
	out := make([]RemoteProblem, 0, len(found))
	for _, f := range found {
		subject := r.Name
		if f.Subject != "" {
			subject += ":" + remote.Printable(f.Subject)
		}
		fix := "on " + r.Name
		if f.Fix != "" {
			fix += ": " + remote.Printable(f.Fix)
		}
		out = append(out, RemoteProblem{Area: remote.Printable(f.Area), Subject: subject, Problem: Problem{Text: remote.Printable(f.Problem), Fix: fix}, Warning: f.Warning})
	}
	return out
}
