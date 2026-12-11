package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type file interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() *Store
}

type Installation interface {
	file
	approval(a *App) (trust.Approval, error)
	needs(a *App) []need
	secrets() []programs.Secret
}

const (
	SourcePlugin = "plugin"
	SourceStream = programs.KindStream
)

type Source struct {
	Kind string `json:"kind" jsonschema:"enum=plugin,enum=program,enum=hook,enum=stream"`
	Name string `json:"name"`
}

func (s *Source) UnmarshalJSON(b []byte) error {
	type plain Source
	return former.Unmarshal(b, (*plain)(s))
}

type need struct {
	permission string
	by         Source
}

func needsOf(perms []string, by Source) []need {
	out := make([]need, len(perms))
	for i, p := range perms {
		out[i] = need{p, by}
	}
	return out
}

const (
	GroupRoutines = "routines"
	GroupHooks    = "hooks"
	GroupStreams  = "streams"
	GroupApps     = "apps"
)

func hookGroup(g string) bool { return g == GroupHooks }

var runGroups = []string{GroupRoutines, GroupHooks}

type subject struct {
	name string
	kind Kind
	hook bool
}

func subjectOf(s *Store, name string, kind Kind) subject {
	return subject{name: name, kind: kind, hook: hookGroup(s.Group)}
}

func subjectNamed(l Layout, name string) (subject, bool) {
	for _, s := range stores {
		if name != "" && slices.Contains(runGroups, s.Group) && s.Exists(l, name) {
			return subjectOf(s, name, s.kindAt(l, name)), true
		}
	}
	return subject{name: name, kind: KindLLM}, false
}

type Kind string

const (
	KindLLM     Kind = "llm"
	KindProgram Kind = "program"
)

var Kinds = []Kind{KindLLM, KindProgram}

func (k Kind) Written() string {
	if k == KindLLM {
		return ""
	}
	return string(k)
}

func ParseKind(s string) (Kind, error) {
	if s == "" {
		return KindLLM, nil
	}
	for _, k := range Kinds {
		if Kind(s) == k {
			return k, nil
		}
	}
	return "", fmt.Errorf("unknown kind %q: llm or program", s)
}

type Store struct {
	Noun         string
	Group        string
	Kind         Kind
	firstUse     bool
	dir          func(Layout) string
	ext          string
	load         func(l Layout) ([]Installation, []Broken, error)
	remove       func(dir, name string) (string, error)
	memories     bool
	taken, clash string
	notFound     func(a *App, name string, have []string) error
	add          func(a *App, name, from string, replace bool) (string, error)
	deleted      func(l Layout, name, path string) string
	kindOf       func(l Layout, name string) Kind
	dataDir      func(l Layout, name string) string
	inUse        func(a *App, name string) error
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

func folderLoad[T any](s *Store, f func(string) programs.Folder[T], installation func(l Layout) func(T) Installation) func(Layout) ([]Installation, []Broken, error) {
	return func(l Layout) ([]Installation, []Broken, error) {
		set, err := f(s.dir(l)).Load()
		if err != nil {
			return nil, nil, err
		}
		of := installation(l)
		var out []Installation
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
		memories: true,
		taken:    "routine %q already exists", clash: ": delete one (neither runs until then)",
		deleted: func(_ Layout, name, path string) string {
			return fmt.Sprintf("Deleted %s (%s) and its settings.", name, path)
		}}
	hookStore = &Store{Noun: "hook", Group: GroupHooks, Kind: KindLLM, dir: Layout.Hooks, dataDir: Layout.HookData,
		remove: folderRemove(hooks.In), taken: "a hook named %q already exists",
		deleted: func(_ Layout, name, _ string) string {
			return fmt.Sprintf("Deleted the hook %s and its settings.", name)
		}}
	streamStore = &Store{Noun: "stream", Group: GroupStreams, Kind: KindProgram, dir: Layout.Streams,
		remove: folderRemove(streams.In), taken: "a stream named %q already exists",
		deleted: func(_ Layout, name, _ string) string { return fmt.Sprintf("Deleted the stream %s.", name) }}
	externalAppStore = &Store{Noun: "app", Group: GroupApps, Kind: KindProgram, dir: Layout.Apps,
		remove: folderRemove(apps.In), taken: "an app named %q already exists",
		deleted: func(_ Layout, name, _ string) string { return fmt.Sprintf("Deleted the app %s.", name) }}
	stores        = []*Store{programStore, llmStore, hookStore, streamStore, externalAppStore}
	settingsOrder = []*Store{llmStore, programStore, hookStore, streamStore}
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
	streamStore.notFound = func(_ *App, name string, _ []string) error { return fmt.Errorf("no stream %q", name) }
	externalAppStore.notFound = func(_ *App, name string, _ []string) error { return fmt.Errorf("no app %q", name) }
}

func noRoutine(a *App, name string, have []string) error {
	switch {
	case hookStore.Exists(a.Layout, name):
		return fmt.Errorf("%s is a hook, not a routine: it runs on its events (`%s hooks show %s`; try it with `%s hooks fire %s --event <file>`)",
			name, product.Command, name, product.Command, name)
	case streamStore.Exists(a.Layout, name):
		return fmt.Errorf("%s is a stream, not a routine (`%s streams show %s`)", name, product.Command, name)
	case externalAppStore.Exists(a.Layout, name):
		return fmt.Errorf("%s is an app, not a routine (`%s apps show %s`)", name, product.Command, name)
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

func (a *App) group(g string) ([]Installation, []Broken, error) {
	var all []Installation
	var broken []Broken
	for _, s := range stores {
		if s.Group == g {
			installations, b, err := s.load(a.Layout)
			if err != nil {
				return nil, nil, err
			}
			all, broken = append(all, installations...), append(broken, b...)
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

func (a *App) find(g, name string) (Installation, error) {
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

func (a *App) installations() ([]Installation, error) {
	var out []Installation
	var first error
	for _, g := range []string{GroupRoutines, GroupHooks, GroupStreams} {
		installations, _, err := a.group(g)
		if first == nil {
			first = err
		}
		out = append(out, installations...)
	}
	return out, first
}

func (a *App) findInstallation(name string) (Installation, error) {
	for _, s := range stores {
		if s.Exists(a.Layout, name) {
			return a.find(s.Group, name)
		}
	}
	return a.find(GroupRoutines, name)
}

func findAs[T any](a *App, g, name string) (T, error) {
	x, err := a.find(g, name)
	t, _ := x.(T)
	return t, err
}

func as[T any](installations []Installation) []T {
	out := make([]T, 0, len(installations))
	for _, x := range installations {
		if t, ok := x.(T); ok {
			out = append(out, t)
		}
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
	if s.inUse != nil && s.Exists(a.Layout, name) {
		if err := s.inUse(a, name); err != nil {
			return Deleted{Store: s}, err
		}
	}
	gone := deletion{store: s, name: name, installations: s.named(a.Layout, name)}
	path, err := s.remove(s.dir(a.Layout), name)
	if err != nil {
		return Deleted{Store: s}, err
	}
	d := Deleted{Store: s, Path: path, Text: s.deleted(a.Layout, name, path)}
	for _, f := range forgetters {
		if err := f.forget(a, gone); err != nil {
			return d, fmt.Errorf("deleted %s, %s: %w", path, f.left, err)
		}
	}
	return d, nil
}

type deletion struct {
	store         *Store
	name          string
	installations []Installation
}

type forgetter struct {
	left   string
	forget func(a *App, d deletion) error
}

var forgetters []forgetter

var (
	forgetSettings = forgetter{left: "but its settings remain", forget: func(a *App, d deletion) error {
		return (settings.Store{Path: a.Layout.Config()}).ResetPrefix(d.store.Key(d.name, ""))
	}}
	forgetSecrets = forgetter{left: "but not its secrets", forget: func(a *App, d deletion) error {
		return a.deleteSecrets(d.secretKeys())
	}}
	forgetMemories = forgetter{left: "but not its memories", forget: func(a *App, d deletion) error {
		if !d.store.memories {
			return nil
		}
		return a.Memories().Forget(d.name)
	}}
)

func (a *App) Enabled(x Installation) (bool, error) {
	vals, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Values()
	if err != nil {
		return false, err
	}
	return vals.Bool(x.Store().Key(x.Name(), "enabled")), nil
}

func (a *App) SetEnabled(x Installation, on bool) error {
	return a.setEnabled(x.Store(), x.Name(), x.Settings(), on)
}

func (a *App) setEnabled(s *Store, name string, defs []settings.Setting, on bool) error {
	_, err := (settings.Store{Path: a.Layout.Config(), Extra: defs}).Set(s.Key(name, "enabled"), fmt.Sprint(on))
	return err
}

func (l Layout) settingsStore() (st settings.Store, skipped []Broken, err error) {
	_ = l.MoveFormerPaths()
	st = settings.Store{Path: l.Config()}
	for _, s := range settingsOrder {
		installations, broken, err := s.load(l)
		if err != nil && s.required {
			return st, nil, err
		}
		for _, x := range installations {
			st.Extra = append(st.Extra, x.Settings()...)
		}
		if s.required {
			skipped = append(skipped, broken...)
		}
	}
	return st, skipped, nil
}

func SecretKey(kind, name, secret string) string { return kind + "/" + name + "/" + secret }

func installationSecret(kind, name string, s programs.Secret) signin.Secret {
	label := s.Prompt
	if label == "" {
		label = s.Name
	}
	sec := signin.Secret{Key: SecretKey(kind, name, s.Name), Label: label}
	for was, now := range former.Kinds() {
		if now == kind {
			sec.Former = append(sec.Former, SecretKey(was, name, s.Name))
		}
	}
	return sec
}

func (s *Store) named(l Layout, name string) []Installation {
	installations, _, _ := s.load(l)
	var out []Installation
	for _, x := range installations {
		if x.Name() == name {
			out = append(out, x)
		}
	}
	return out
}

func (d deletion) secretKeys() []string {
	var keys []string
	for _, x := range d.installations {
		for _, sec := range x.secrets() {
			is := installationSecret(d.store.Noun, d.name, sec)
			keys = append(append(keys, is.Key), is.Former...)
		}
	}
	return keys
}

func (a *App) deleteSecrets(keys []string) error {
	for _, k := range keys {
		if err := a.Plugins.Secrets.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return err
		}
	}
	return nil
}
