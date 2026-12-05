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

// RemoteCache is what the scheduler keeps of a remote's latest state.
type RemoteCache struct {
	State    runstatus.RemoteState `json:"state"`
	Since    time.Time             `json:"since"`
	LastSeen *time.Time            `json:"lastSeen,omitempty"`
	Version  string                `json:"version,omitempty"`
	Problem  string                `json:"problem,omitempty"`
}

// RemoteInfo is a remote as `remotes list` shows it.
type RemoteInfo struct {
	Name        string     `json:"name"`
	Destination string     `json:"destination"`
	Command     string     `json:"command"`
	State       string     `json:"state" jsonschema:"enum=connected,enum=unreachable,enum=incompatible,enum=unknown"`
	Version     string     `json:"version,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	LastSeen    *time.Time `json:"lastSeen,omitempty"`
	Problem     string     `json:"problem,omitempty"`
}

// RemoteAdded is a remote just added, and the line that limits a key to its sessions.
type RemoteAdded struct {
	RemoteInfo
	AuthorizedKeys string `json:"authorizedKeys"`
}

// Remotes lists the remotes, with what the scheduler last knew of each.
func (a *App) Remotes() []RemoteInfo {
	out := []RemoteInfo{}
	for name, r := range a.Config.Remotes {
		info := RemoteInfo{Name: name, Destination: r.Destination, Command: r.Command, State: "unknown"}
		var c RemoteCache
		if b, err := os.ReadFile(a.Layout.RemoteCache(name)); err == nil && json.Unmarshal(b, &c) == nil && c.State != "" {
			info.State, info.Version, info.LastSeen, info.Problem = string(c.State), c.Version, c.LastSeen, c.Problem
			info.Since = &c.Since
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// AddRemote checks a remote answers as this app, then saves it.
func (a *App) AddRemote(ctx context.Context, name, destination, command string) (RemoteAdded, error) {
	if command == "" {
		command = product.Command
	}
	r := config.RemoteCore{Destination: destination, Command: command}
	if err := config.ValidateRemote(name, r); err != nil {
		return RemoteAdded{}, err
	}
	if _, ok := a.Config.Remotes[name]; ok {
		return RemoteAdded{}, fmt.Errorf("%s is already a remote: `%s remotes remove %s` first", name, product.Command, name)
	}
	checked := a.checkRemote(ctx, name, r)
	if checked.State != string(runstatus.RemoteConnected) {
		why := checked.Problem
		if !strings.ContainsAny(command, `/\`) && checked.State == string(runstatus.RemoteUnreachable) {
			why += fmt.Sprintf(". If %s isn't on the PATH an SSH session gets there, give its path: --command ~/.local/bin/%s", command, product.Command)
		}
		return RemoteAdded{}, fmt.Errorf("%s: %s", name, why)
	}
	if err := config.SetRemote(a.Layout.Config(), name, r); err != nil {
		return RemoteAdded{}, err
	}
	return RemoteAdded{RemoteInfo: checked.RemoteInfo, AuthorizedKeys: authorizedKeys(checked.executable)}, nil
}

func authorizedKeys(executable string) string {
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(executable + " serve")
	return `restrict,command="` + quoted + `"`
}

// RemoveRemote removes a remote and what the scheduler kept of it.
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
			return err
		}
	}
	return nil
}

type checkedRemote struct {
	RemoteInfo
	executable string
}

// CheckRemotes connects to each remote (or the one named) now.
func (a *App) CheckRemotes(ctx context.Context, name string) ([]RemoteInfo, error) {
	names := []string{name}
	if name == "" {
		names = names[:0]
		for _, r := range a.Remotes() {
			names = append(names, r.Name)
		}
	} else if _, ok := a.Config.Remotes[name]; !ok {
		return nil, fmt.Errorf("no remote %q", name)
	}
	out := []RemoteInfo{}
	for _, n := range names {
		out = append(out, a.checkRemote(ctx, n, a.Config.Remotes[n]).RemoteInfo)
	}
	return out, nil
}

func (a *App) checkRemote(ctx context.Context, name string, r config.RemoteCore) checkedRemote {
	info := RemoteInfo{Name: name, Destination: r.Destination, Command: r.Command, State: string(runstatus.RemoteConnected)}
	c, err := remote.Dial(ctx, RemoteTransport(r))
	var incompatible *remote.IncompatibleError
	switch {
	case errors.As(err, &incompatible):
		info.State, info.Version, info.Problem = string(runstatus.RemoteIncompatible), incompatible.Theirs.Version, err.Error()
		return checkedRemote{RemoteInfo: info}
	case err != nil:
		info.State, info.Problem = string(runstatus.RemoteUnreachable), err.Error()
		return checkedRemote{RemoteInfo: info}
	}
	defer func() { _ = c.Close() }()
	info.Version = c.Hello.Version
	res, err := c.Do(ctx, "status", nil)
	switch {
	case err != nil:
		info.State, info.Problem = string(runstatus.RemoteUnreachable), err.Error()
	case res.ExitCode != 0:
		info.State, info.Problem = string(runstatus.RemoteUnreachable), "its status: "+strings.TrimSpace(res.Error)
	}
	executable := c.Hello.Executable
	if executable == "" {
		executable = r.Command
	}
	return checkedRemote{RemoteInfo: info, executable: executable}
}
