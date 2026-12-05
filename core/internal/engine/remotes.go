package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// RemoteTransport is how a remote is reached: the system's ssh, sharing connections in ~/.ssh/<command>.
var RemoteTransport = func(r config.RemoteCore) remote.Transport {
	dir := ""
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, ".ssh", product.Command)
	}
	return remote.SSH("ssh", r.Destination, r.Command, false, dir)
}

// RemoteCache is what the scheduler keeps of a remote: its entry in run status, and its last hello.
type RemoteCache struct {
	runstatus.Remote
	Hello *remote.Hello `json:"hello,omitempty"`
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

// RemotesCheck is each remote as it answered now, and what keeps ssh from the SSH agent here.
type RemotesCheck struct {
	Remotes      []RemoteInfo `json:"remotes"`
	AgentProblem string       `json:"agentProblem,omitempty"`
}

// Remotes lists the remotes, with what the scheduler last knew of each.
func (a *App) Remotes() []RemoteInfo {
	out := []RemoteInfo{}
	for name, r := range a.Config.Remotes {
		info := RemoteInfo{Name: name, Destination: r.Destination, Command: r.Command, State: runstatus.RemoteUnknown}
		var c RemoteCache
		if b, err := os.ReadFile(a.Layout.RemoteCache(name)); err == nil && json.Unmarshal(b, &c) == nil && c.State != "" {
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

// AddRemote checks a remote answers as this app, then saves it (replacing an entry of that name).
func (a *App) AddRemote(ctx context.Context, name, destination, command string) (RemoteAdded, error) {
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

// RemoveRemote removes a remote, then what the scheduler kept of it.
func (a *App) RemoveRemote(name string) error {
	removed, err := config.RemoveRemote(a.Layout.Config(), name)
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("no remote %q", name)
	}
	for _, f := range []string{a.Layout.RemoteCache(name), a.Layout.RemoteNotifications(name)} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "warning: removed %s, but not %s: %v\n", name, f, err)
		}
	}
	return nil
}

type checkedRemote struct {
	RemoteInfo
	executable string
}

// CheckRemotes connects to each remote (or the one named) now.
func (a *App) CheckRemotes(ctx context.Context, name string) (RemotesCheck, error) {
	out := RemotesCheck{Remotes: []RemoteInfo{}, AgentProblem: remote.AgentProblem()}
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
	case res.ExitCode != 0:
		info.Problem = "its status failed: " + remote.Printable(strings.TrimSpace(res.Error))
	case !c.Hello.SchedulerAlive:
		info.Problem = "its scheduler isn't running"
	}
	return checkedRemote{RemoteInfo: info, executable: c.Hello.Executable}
}
