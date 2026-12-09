package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

type Item interface {
	file
	approval(a *App) (trust.Approval, error)
	needs(a *App) []need
	secrets() []programs.Secret
}

const (
	GroupRoutines = "routines"
	GroupHooks    = "hooks"
	GroupWatchers = "watchers"
)

type Store struct {
	Noun         string
	Group        string
	Kind         Kind
	firstUse     bool
	dir          func(Layout) string
	ext          string
	load         func(l Layout) ([]Item, []Broken, error)
	remove       func(dir, name string) (string, error)
	forget       func(a *App, name string) error
	taken, clash string
	notFound     func(a *App, name string, have []string) error
	add          func(a *App, name, from string, replace bool) (string, error)
	deleted      func(l Layout, name, path string) string
	kindOf       func(l Layout, name string) Kind
	dataDir      func(l Layout, name string) string
	required     bool
}

func (s *Store) Exists(l Layout, name string) bool {
	info, err := os.Stat(s.path(l, name))
	return err == nil && (s.ext != "" || info.IsDir())
}

func (s *Store) kindAt(l Layout, name string) Kind {
	if s.kindOf != nil {
		return s.kindOf(l, name)
	}
	return s.Kind
}

func (s *Store) data(l Layout, name string) string {
	if s.dataDir == nil {
		return ""
	}
	return s.dataDir(l, name)
}

func (s *Store) subject(name string, kind Kind) subject {
	return subject{name: name, kind: kind, hook: s.Group == GroupHooks}
}

var runGroups = []string{GroupRoutines, GroupHooks}

func (s *Store) path(l Layout, name string) string { return filepath.Join(s.dir(l), name+s.ext) }

func storeOf(noun string) *Store {
	for _, s := range stores {
		if s.Noun == noun {
			return s
		}
	}
	return nil
}

func (s *Store) Key(name, field string) string { return s.Group + "." + name + "." + field }

func folderRemove[T any](f func(string) programs.Folder[T]) func(dir, name string) (string, error) {
	return func(dir, name string) (string, error) { return f(dir).Delete(name) }
}

func folderLoad[T any](s *Store, f func(string) programs.Folder[T], item func(l Layout) func(T) Item) func(Layout) ([]Item, []Broken, error) {
	return func(l Layout) ([]Item, []Broken, error) {
		set, err := f(s.dir(l)).Load()
		if err != nil {
			return nil, nil, err
		}
		of := item(l)
		var out []Item
		for _, x := range set.Items {
			out = append(out, of(x))
		}
		var broken []Broken
		for _, e := range set.Errors {
			broken = append(broken, Broken{Kind: s.Kind, Name: e.Name, Path: e.Path, Err: e.Err})
		}
		return out, broken, nil
	}
}

var (
	programStore = &Store{Noun: "program", Group: GroupRoutines, Kind: KindProgram, required: true, dir: Layout.Programs, dataDir: Layout.ProgramData,
		remove: folderRemove(programs.In),
		taken:  "a program named %q already exists", clash: ": delete one (neither runs until then)",
		deleted: func(l Layout, name, _ string) string {
			return fmt.Sprintf("Deleted the program %s and its settings (its data folder %s is kept).", name, l.ProgramData(name))
		}}
	llmStore = &Store{Noun: "routine", Group: GroupRoutines, Kind: KindLLM, firstUse: true, required: true, dir: Layout.Routines,
		ext: routines.Ext, remove: routines.Delete,
		forget: func(a *App, name string) error { return a.Memories().Forget(name) },
		taken:  "routine %q already exists", clash: ": delete one (neither runs until then)",
		deleted: func(_ Layout, name, path string) string {
			return fmt.Sprintf("Deleted %s (%s) and its settings.", name, path)
		}}
	hookStore = &Store{Noun: "hook", Group: GroupHooks, Kind: KindLLM, dir: Layout.Hooks, dataDir: Layout.HookData,
		remove: folderRemove(hooks.In), taken: "a hook named %q already exists",
		deleted: func(_ Layout, name, _ string) string {
			return fmt.Sprintf("Deleted the hook %s and its settings.", name)
		}}
	watcherStore = &Store{Noun: "watcher", Group: GroupWatchers, Kind: KindProgram, dir: Layout.Watchers,
		remove: folderRemove(watchers.In), taken: "a watcher named %q already exists",
		deleted: func(_ Layout, name, _ string) string { return fmt.Sprintf("Deleted the watcher %s.", name) }}
	stores        = []*Store{programStore, llmStore, hookStore, watcherStore}
	settingsOrder = []*Store{llmStore, programStore, hookStore, watcherStore}
)

func init() {
	hookStore.kindOf = func(l Layout, name string) Kind {
		if _, err := os.Stat(filepath.Join(l.Hooks(), name, hooks.DescriptionFile)); err == nil {
			return KindProgram
		}
		return KindLLM
	}
	llmStore.notFound, programStore.notFound = noRoutine, noRoutine
	hookStore.notFound = func(a *App, name string, have []string) error {
		if why := a.takenElsewhere(name, GroupHooks); why != "" {
			return fmt.Errorf("no hook %q: %s", name, why)
		}
		if len(have) == 0 {
			return fmt.Errorf("no hook %q: there are no hooks", name)
		}
		return fmt.Errorf("no hook %q (have: %s)", name, strings.Join(have, ", "))
	}
	watcherStore.notFound = func(_ *App, name string, _ []string) error { return fmt.Errorf("no watcher %q", name) }
	programStore.add = func(a *App, name, from string, replace bool) (string, error) {
		p, err := a.AddProgram(name, from, replace)
		return p.Path, err
	}
	hookStore.add = func(a *App, name, from string, replace bool) (string, error) {
		h, err := a.AddHook(name, from, replace)
		return h.Path, err
	}
	watcherStore.add = func(a *App, name, from string, replace bool) (string, error) {
		w, err := a.AddWatcher(name, from, replace)
		return w.Path, err
	}
	programStore.load = folderLoad(programStore, programs.In, func(Layout) func(programs.Program) Item {
		return func(p programs.Program) Item { return routineOf(&program{p: p}) }
	})
	llmStore.load = func(l Layout) ([]Item, []Broken, error) {
		set, err := routines.Load(l.Routines())
		if err != nil {
			return nil, nil, err
		}
		var out []Item
		for _, r := range set.Routines {
			out = append(out, routineOf(&llmRoutine{r: r, set: set}))
		}
		var broken []Broken
		for _, e := range set.Errors {
			broken = append(broken, Broken{Kind: KindLLM, Name: strings.TrimSuffix(filepath.Base(e.Path), routines.Ext), Path: e.Path, Err: e.Err})
		}
		return out, broken, nil
	}
	hookStore.load = folderLoad(hookStore, hooks.In, func(l Layout) func(hooks.Hook) Item {
		partials, err := routines.Load(l.Routines())
		if err != nil {
			partials = nil
		}
		return func(h hooks.Hook) Item { return hookOf(h, partials) }
	})
	watcherStore.load = folderLoad(watcherStore, watchers.In, func(Layout) func(watchers.Watcher) Item {
		return func(w watchers.Watcher) Item { return &watcher{w: w} }
	})
}

func noRoutine(a *App, name string, have []string) error {
	switch {
	case hookStore.Exists(a.Layout, name):
		return fmt.Errorf("%s is a hook, not a routine: it runs on its events (`%s hooks show %s`; try it with `%s hooks fire %s --event <file>`)",
			name, product.Command, name, product.Command, name)
	case watcherStore.Exists(a.Layout, name):
		return fmt.Errorf("%s is a watcher, not a routine (`%s watchers show %s`)", name, product.Command, name)
	case len(have) == 0:
		return fmt.Errorf("no routine %q: there are no routines installed", name)
	}
	return fmt.Errorf("no routine %q (have: %s)", name, strings.Join(have, ", "))
}

type Broken struct {
	Kind Kind
	Name string
	Path string
	Err  error
}

func (b Broken) Error() string { return fmt.Sprintf("%s: %v", b.Path, b.Err) }

func (a *App) group(g string) ([]Item, []Broken, error) {
	var all []Item
	var broken []Broken
	for _, s := range stores {
		if s.Group == g {
			items, b, err := s.load(a.Layout)
			if err != nil {
				return nil, nil, err
			}
			all, broken = append(all, items...), append(broken, b...)
		}
	}
	count := map[string]int{}
	for _, x := range all {
		count[x.Name()]++
	}
	for _, b := range broken {
		count[b.Name]++
	}
	kept := all[:0]
	for _, x := range all {
		var err error
		if count[x.Name()] > 1 {
			err = bothKinds(x.Name())
		} else if why := a.takenElsewhere(x.Name(), g); why != "" {
			err = errors.New(why + x.Store().clash)
		}
		if err == nil {
			kept = append(kept, x)
			continue
		}
		broken = append(broken, Broken{Kind: x.Store().kindAt(a.Layout, x.Name()), Name: x.Name(), Path: x.Path(), Err: err})
	}
	for i, b := range broken {
		if count[b.Name] > 1 {
			broken[i].Err = bothKinds(b.Name)
		}
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Name() < kept[j].Name() })
	sort.Slice(broken, func(i, j int) bool { return broken[i].Name < broken[j].Name })
	return kept, broken, nil
}

func bothKinds(name string) error {
	return fmt.Errorf("%s is both an LLM routine and a program: delete one (neither runs until then)", name)
}

func (a *App) find(g, name string) (Item, error) {
	all, broken, err := a.group(g)
	if err != nil {
		return nil, err
	}
	have := make([]string, 0, len(all))
	for _, x := range all {
		if x.Name() == name {
			return x, nil
		}
		have = append(have, x.Name())
	}
	for _, b := range broken {
		if b.Name == name {
			return nil, b
		}
	}
	for _, s := range stores {
		if s.Group == g {
			return nil, s.notFound(a, name, have)
		}
	}
	return nil, fmt.Errorf("no group %q", g)
}

func (a *App) items() ([]Item, error) {
	var out []Item
	var first error
	for _, g := range []string{GroupRoutines, GroupHooks, GroupWatchers} {
		items, _, err := a.group(g)
		if first == nil {
			first = err
		}
		out = append(out, items...)
	}
	return out, first
}

func (a *App) FindItem(name string) (Item, error) {
	for _, s := range stores {
		if s.Exists(a.Layout, name) {
			return a.find(s.Group, name)
		}
	}
	return a.find(GroupRoutines, name)
}

func (a *App) FindAny(name string) (*Hook, error) {
	g := GroupRoutines
	if hookStore.Exists(a.Layout, name) {
		g = GroupHooks
	}
	return findAs[*Hook](a, g, name)
}

func (a *App) runnables() ([]*Hook, error) {
	var out []*Hook
	for _, g := range runGroups {
		items, _, err := a.group(g)
		if err != nil {
			return nil, err
		}
		out = append(out, as[*Hook](items)...)
	}
	return out, nil
}

func findAs[T any](a *App, g, name string) (T, error) {
	x, err := a.find(g, name)
	t, _ := x.(T)
	return t, err
}

func as[T any](items []Item) []T {
	out := make([]T, 0, len(items))
	for _, x := range items {
		out = append(out, x.(T))
	}
	return out
}

func (a *App) takenElsewhere(name, g string) string {
	for _, s := range stores {
		if s.Group != g && s.Exists(a.Layout, name) {
			return fmt.Sprintf(s.taken, name)
		}
	}
	return ""
}

func (a *App) NameTaken(name string) string { return a.takenElsewhere(name, "") }

type Deleted struct {
	Store      *Store
	Path, Text string
}

func (a *App) Delete(g, name string) (Deleted, error) {
	var s *Store
	for _, st := range stores {
		if st.Group == g && (s == nil || !s.Exists(a.Layout, name) && st.Exists(a.Layout, name)) {
			s = st
		}
	}
	signIns := a.SignIns()
	keys := signIns.Keys(name, s.Noun)
	path, err := s.remove(s.dir(a.Layout), name)
	if err != nil {
		return Deleted{Store: s}, err
	}
	d := Deleted{Store: s, Path: path, Text: s.deleted(a.Layout, name, path)}
	_ = a.ForgetInstall(name)
	if err := (settings.Store{Path: a.Layout.Config()}).ResetPrefix(s.Key(name, "")); err != nil {
		return d, fmt.Errorf("deleted %s, but its settings remain: %w", path, err)
	}
	if err := a.TrustStore().Forget(name); err != nil {
		return d, fmt.Errorf("deleted %s, but not its trust: %w", path, err)
	}
	if err := signIns.Delete(keys); err != nil {
		return d, fmt.Errorf("deleted %s, but not its secrets: %w", path, err)
	}
	if s.forget != nil {
		if err := s.forget(a, name); err != nil {
			return d, fmt.Errorf("deleted %s, but not its memories: %w", path, err)
		}
	}
	return d, nil
}

func (a *App) Enabled(x Item) (bool, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return false, err
	}
	return vals.Bool(x.Store().Key(x.Name(), "enabled")), nil
}

func (a *App) SetEnabled(x Item, on bool) error {
	return a.setEnabled(x.Store(), x.Name(), x.Settings(), on)
}

func (a *App) setEnabled(s *Store, name string, defs []settings.Setting, on bool) error {
	_, err := (settings.Store{Path: a.Layout.Config(), Extra: defs}).Set(s.Key(name, "enabled"), fmt.Sprint(on))
	return err
}

func (l Layout) SettingsStore() (st settings.Store, skipped []Broken, err error) {
	st = settings.Store{Path: l.Config()}
	for _, s := range settingsOrder {
		items, broken, err := s.load(l)
		if err != nil && s.required {
			return st, nil, err
		}
		for _, x := range items {
			st.Extra = append(st.Extra, x.Settings()...)
		}
		if s.required {
			skipped = append(skipped, broken...)
		}
	}
	return st, skipped, nil
}

func WatcherItem(w watchers.Watcher) Item { return &watcher{w: w} }
