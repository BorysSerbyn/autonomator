package engine

import (
	"fmt"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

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

func init() {
	watcherStore.load = folderLoad(watcherStore, watchers.In, func(Layout) func(watchers.Watcher) Item {
		return func(w watchers.Watcher) Item { return &watcher{w: w} }
	})
	watcherStore.add = func(a *App, name, from string, replace bool) (string, error) {
		w, err := a.AddWatcher(name, from, replace)
		return w.Path, err
	}
}

func WatcherItem(w watchers.Watcher) Item { return &watcher{w: w} }

func (a *App) AddWatcher(name, from string, replace bool) (watchers.Watcher, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return watchers.Watcher{}, err
	}
	parsed, err := watchers.Parse(name, string(raw))
	if err != nil {
		return watchers.Watcher{}, err
	}
	if err := a.secretNameFree(name, watcherStore.Noun, parsed.Program.Secrets); err != nil {
		return watchers.Watcher{}, err
	}
	return add(a, watcherStore, watchers.In(a.Layout.Watchers()), name, from, replace, nil)
}

type WatcherEvent struct {
	Type  string   `json:"type"`
	Label string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Hooks []string `json:"hooks" desc:"Hooks are the hooks that act on it: those listening for its type, and\nthose listening for every type."`
}

func WatcherEvents(w watchers.Watcher, on []hooks.Hook) []WatcherEvent {
	out := make([]WatcherEvent, 0, len(w.Events))
	for _, e := range w.Events {
		ev := WatcherEvent{Type: e.Type, Label: e.Label, Hooks: []string{}}
		for _, h := range on {
			if h.On.Matches(e.Type) {
				ev.Hooks = append(ev.Hooks, h.Name)
			}
		}
		out = append(out, ev)
	}
	return out
}

func WatcherHint(w watchers.Watcher) string {
	if w.Declared() {
		return ""
	}
	return "it doesn't declare the events it prints: list them under events in its " + watchers.DescriptionFile +
		" (like key.end: End key pressed), so hooks pick from them and say what each means"
}

func (a *App) Watchers() ([]watchers.Watcher, []Broken, error) {
	items, broken, err := a.group(GroupWatchers)
	var out []watchers.Watcher
	for _, x := range as[*watcher](items) {
		out = append(out, x.w)
	}
	return out, broken, err
}

func (a *App) FindWatcher(name string) (watchers.Watcher, error) {
	x, err := findAs[*watcher](a, GroupWatchers, name)
	if err != nil {
		return watchers.Watcher{}, err
	}
	return x.w, nil
}

func (a *App) WatcherUntrusted(w watchers.Watcher) (string, error) {
	why, _, err := a.untrusted(WatcherItem(w), "changed since you trusted it: %s")
	return why, err
}

func (a *App) WatcherStates() map[string]*watchers.WatcherState {
	st, err := watchers.LoadState(a.Layout.WatcherState())
	if err != nil {
		return nil
	}
	return st.Watchers
}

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
		v, stored, err := signin.Stored(a.Plugins.Secrets, itemSecret(w.Program.Kind, w.Name, s))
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
