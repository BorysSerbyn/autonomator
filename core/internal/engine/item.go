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

// Item is anything kept in one of the app's folders: an LLM routine, a
// program, a hook or a watcher. What they share goes through it: names
// unique across them, finding, trusting, pausing and deleting them, their
// settings, permissions and secrets. Routines and hooks run (Hook); a
// watcher is how hooks hear events, and is only an Item.
type Item interface {
	file
	// approval is what trusting it approves, as it is now.
	approval(a *App) (trust.Approval, error)
	// needs are the permissions it needs, with what declares each.
	needs(a *App) []need
	// secrets are the secrets it's given of its own (a program's, a program
	// hook's or a watcher's).
	secrets() []programs.Secret
}

// Groups of items: each has its commands, and its items' settings are
// <group>.<name>.<field>.
const (
	GroupRoutines = "routines"
	GroupHooks    = "hooks"
	GroupWatchers = "watchers"
)

// Store is one of the app's folders: LLM routines, programs, hooks or
// watchers.
type Store struct {
	// Noun is what it keeps (routine, program, hook, watcher): the kind of
	// its items' sign-ins and of what needs a permission.
	Noun string
	// Group is the group its items are in: names are unique across groups,
	// and commands find items in their own.
	Group string
	// Kind is the kind a broken one's record has.
	Kind Kind
	// firstUse: what it has is trusted as it is when trust is first used
	// (InitTrust): it existed before trust did.
	firstUse bool
	dir      func(Layout) string
	// ext is its items' files' extension (none: each is a folder).
	ext string
	// load is what it has, and what doesn't load.
	load func(l Layout) ([]Item, []Broken, error)
	// remove deletes the file or folder of the one named name, returning its
	// file's path; forget, what else it keeps of it.
	remove func(dir, name string) (string, error)
	forget func(a *App, name string) error
	// taken says a name it has is taken; clash what a clash adds.
	taken, clash string
	// notFound is why there's no item of its group named name (have are
	// the names it has).
	notFound func(a *App, name string, have []string) error
	// add adds the one described by the file at from as name, or (replace)
	// updates it, returning its file's path (nil: it's never added from a
	// folder template).
	add func(a *App, name, from string, replace bool) (string, error)
	// deleted says the one named name, whose file was path, is deleted.
	deleted func(l Layout, name, path string) string
	kindOf  func(l Layout, name string) Kind
	dataDir func(l Layout, name string) string
	// required: settings can't be listed without its folder, and what of it
	// doesn't load is warned about (a routine's or a program's).
	required bool
}

// Exists reports whether it has one, loadable or not, named name.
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

// path is the file or folder of the one named name.
func (s *Store) path(l Layout, name string) string { return filepath.Join(s.dir(l), name+s.ext) }

// storeOf is the store whose noun is noun (a template's kind).
func storeOf(noun string) *Store {
	for _, s := range stores {
		if s.Noun == noun {
			return s
		}
	}
	return nil
}

// Key is the key of an item's setting: <group>.<name>.<field>.
func (s *Store) Key(name, field string) string { return s.Group + "." + name + "." + field }

func folderRemove[T any](f func(string) programs.Folder[T]) func(dir, name string) (string, error) {
	return func(dir, name string) (string, error) { return f(dir).Delete(name) }
}

// folderLoad loads a folder's items, each made an Item by item.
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

// The stores, in the order a name in more than one is reported, found and
// deleted: a program before an LLM routine.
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
	stores = []*Store{programStore, llmStore, hookStore, watcherStore}
	// settingsOrder is the order settings lists their items' settings in.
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

// noRoutine is why there's no routine named name.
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

// Broken is something that doesn't load, so it can't run: its file is
// broken, or its name is taken twice.
type Broken struct {
	Kind Kind
	Name string
	Path string
	Err  error
}

func (b Broken) Error() string { return fmt.Sprintf("%s: %v", b.Path, b.Err) }

// group is every item in group g, sorted by name, and those that don't
// load. A name taken twice is broken: neither runs until one is deleted.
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
		kind := x.Store().Kind
		if r, ok := x.(*Hook); ok {
			kind = r.Kind()
		}
		if count[x.Name()] > 1 {
			broken = append(broken, Broken{Kind: kind, Name: x.Name(), Path: x.Path(), Err: bothKinds(x.Name())})
			continue
		}
		if why := a.takenElsewhere(x.Name(), g); why != "" { // files made by hand
			broken = append(broken, Broken{Kind: kind, Name: x.Name(), Path: x.Path(), Err: errors.New(why + x.Store().clash)})
			continue
		}
		kept = append(kept, x)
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

// find is the item of group g named name.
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

// items is every item that loads, of every group, and the first error
// reading a group (the others are read).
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

// FindItem is the routine, program, hook or watcher named name.
func (a *App) FindItem(name string) (Item, error) {
	for _, s := range stores {
		if s.Exists(a.Layout, name) {
			return a.find(s.Group, name)
		}
	}
	return a.find(GroupRoutines, name)
}

// FindAny is the routine, program or hook named name: what commands that
// take any of them (pause, resume, trust, stop) find.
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

// findAs is find's item as a T.
func findAs[T any](a *App, g, name string) (T, error) {
	x, err := a.find(g, name)
	t, _ := x.(T)
	return t, err
}

// as is each of items as a T.
func as[T any](items []Item) []T {
	out := make([]T, 0, len(items))
	for _, x := range items {
		out = append(out, x.(T))
	}
	return out
}

// takenElsewhere says what outside group g has name ("" when nothing does):
// names are unique across routines, programs, hooks and watchers, so runs,
// trust and settings never mix them up.
func (a *App) takenElsewhere(name, g string) string {
	for _, s := range stores {
		if s.Group != g && s.Exists(a.Layout, name) {
			return fmt.Sprintf(s.taken, name)
		}
	}
	return ""
}

// NameTaken says whether a routine of either kind, a hook or a watcher
// already has name (a new one may not take it), or "" when none does.
func (a *App) NameTaken(name string) string { return a.takenElsewhere(name, "") }

// Deleted is what Delete deleted: the store it was in, its file's path,
// and the text saying so.
type Deleted struct {
	Store      *Store
	Path, Text string
}

// Delete deletes the item of group g named name (a broken one too): its
// file or folder, settings, trust and secrets, and an LLM routine's
// memories; its run history and data folder are kept. A name in more than
// one of g's stores is deleted from the first that has it.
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
	_ = a.ForgetInstall(name) // a record left behind only makes a later one of its name look installed from it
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

// Enabled is whether x is on: a routine or a hook enabled, a watcher not
// paused (<group>.<name>.enabled).
func (a *App) Enabled(x Item) (bool, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return false, err
	}
	return vals.Bool(x.Store().Key(x.Name(), "enabled")), nil
}

// SetEnabled turns x on or off (pauses or resumes it).
func (a *App) SetEnabled(x Item, on bool) error {
	return a.setEnabled(x.Store(), x.Name(), x.Settings(), on)
}

func (a *App) setEnabled(s *Store, name string, defs []settings.Setting, on bool) error {
	_, err := (settings.Store{Path: a.Layout.Config(), Extra: defs}).Set(s.Key(name, "enabled"), fmt.Sprint(on))
	return err
}

// SettingsStore is the settings with every item's own (routines.<name>.*,
// hooks.<name>.*, watchers.<name>.*); skipped are those of a required
// store that don't load, and a folder that isn't required is left out when
// it can't be read. It reads only the folders, so it works with a config
// the app won't load.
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

// WatcherItem is w as an Item.
func WatcherItem(w watchers.Watcher) Item { return &watcher{w: w} }
