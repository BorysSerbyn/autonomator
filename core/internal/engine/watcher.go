package engine

import (
	"fmt"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Watchers are programs the daemon runs to hear about events, for hooks.
// Like a program, a watcher is trusted by checksum, and what runs is the
// app's copy; it runs while it's trusted, not paused, and a hook that's on
// listens to it.

// watcher is a watcher as an Item.
type watcher struct{ w watchers.Watcher }

func (w *watcher) Name() string                 { return w.w.Name }
func (w *watcher) Path() string                 { return w.w.Path }
func (w *watcher) Description() string          { return w.w.Description }
func (w *watcher) Source() string               { return w.w.Source }
func (w *watcher) Settings() []settings.Setting { return w.w.Program.Settings() }
func (w *watcher) Store() *Store                { return watcherStore }
func (w *watcher) secrets() []programs.Secret   { return w.w.Program.Secrets }
func (w *watcher) needs(*App) []need {
	return needsOf(w.w.Program.Permissions, PermissionSource{SourceWatcher, w.w.Name})
}

// approval: its executable and description file by checksum, its secrets,
// and the events it declares.
func (w *watcher) approval(*App) (trust.Approval, error) {
	sum, err := programs.Checksum(w.w.Program.Executable)
	if err != nil {
		return trust.Approval{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	tp := &trust.Program{Executable: sum, Description: programs.ChecksumText(w.w.Source)}
	for _, s := range w.w.Program.Secrets {
		tp.Secrets = append(tp.Secrets, s.Name)
	}
	for _, e := range w.w.Events {
		if tp.Events == nil {
			tp.Events = map[string]string{}
		}
		tp.Events[e.Type] = e.Label
	}
	return trust.Approval{Watcher: tp, Permissions: w.w.Program.Permissions}, nil
}

// Watchers are every watcher, and those that don't load. A name a routine or
// a hook has too is broken for the watcher.
func (a *App) Watchers() ([]watchers.Watcher, []Broken, error) {
	items, broken, err := a.group(GroupWatchers)
	var out []watchers.Watcher
	for _, x := range items {
		out = append(out, x.(*watcher).w)
	}
	return out, broken, err
}

// FindWatcher is the watcher named name.
func (a *App) FindWatcher(name string) (watchers.Watcher, error) {
	x, err := findAs[*watcher](a, GroupWatchers, name)
	if err != nil {
		return watchers.Watcher{}, err
	}
	return x.w, nil
}

// WatcherUntrusted says why a watcher may not run ("" when it may): it was
// never trusted, or isn't what was.
func (a *App) WatcherUntrusted(w watchers.Watcher) (string, error) {
	why, _, err := a.untrusted(WatcherItem(w), "changed since you trusted it: %s")
	return why, err
}

// WatcherState is what the daemon last recorded of the watcher named name
// (nil: nothing, or it can't be read).
func (a *App) WatcherState(name string) *watchers.WatcherState {
	st, err := watchers.LoadState(a.Layout.WatcherState())
	if err != nil {
		return nil
	}
	return st.Watchers[name]
}

// watcherInvocation is how a watcher runs: the app's copy, checked against
// what was trusted right before it starts, with a program's environment (a
// fixed PATH, HOME, its secrets), in its own folder.
func (a *App) watcherInvocation(w watchers.Watcher) (programs.Invocation, error) {
	trusted, _, err := a.TrustStore().Load()
	if err != nil {
		return programs.Invocation{}, err
	}
	sum, err := programs.Checksum(w.Program.Executable)
	if err != nil {
		return programs.Invocation{}, fmt.Errorf("its executable can't be read: %w", err)
	}
	if rec, ok := trusted.Routines[w.Name]; !ok || rec.Watcher == nil || rec.Watcher.Executable != sum {
		return programs.Invocation{}, fmt.Errorf("its executable isn't the one you trusted: review it with `%s watchers trust %s`", product.Command, w.Name)
	}
	vars := map[string]string{}
	for _, s := range w.Program.Secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, programSecret(w.Program.Kind, w.Name, s))
		switch {
		case err != nil:
			return programs.Invocation{}, fmt.Errorf("its secret %s can't be read: %w", s.Name, err)
		case !stored:
			return programs.Invocation{}, &mcp.NeedsReauthError{Server: w.Name, Cause: fmt.Errorf("its secret %s isn't stored", s.Name)}
		}
		vars[s.Env] = v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return programs.Invocation{}, err
	}
	dir := a.Layout.WatcherData(w.Name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return programs.Invocation{}, err
	}
	return programs.Invocation{Executable: w.Program.Executable, Args: w.Program.Args, Dir: dir, Env: programs.Environment(home, vars)}, nil
}
