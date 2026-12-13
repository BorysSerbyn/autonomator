package engine

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type file interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() Store
}

type Installation interface {
	file
	approval(a *App) (trust.Approval, error)
	Dependencies(a *App) Dependencies
	secrets() []programs.Secret
	turnOn(a *App) (TurnOn, error)
}

type Store interface {
	templates.Form
	Name() string
	Tree() string
	Key(name, field string) string
	Exists(l Layout, name string) bool
	hash(l Layout, name string) (string, error)
	secretPrefix() string
	load(l Layout) ([]Installation, []Broken, error)
	add(a *App, name, from string, replace bool) (string, error)
	remove(l Layout, name string) (string, error)
	deleted(l Layout, name, path string) string
	installed(id, name, path string) string
	missing(a *App, name string, have []string) error
	installFix(name string) string
	inUse(a *App, name string) error
	forget(a *App, name string) error
	data(l Layout, name string) string
}

type place struct {
	name, noun string
	tree       string
	descFiles  []string
	dir        func(Layout) string
	required   bool
}

func (p place) Name() string               { return p.name }
func (p place) Tree() string               { return cmp.Or(p.tree, p.name) }
func (p place) Noun() string               { return p.noun }
func (p place) Required() bool             { return p.required }
func (p place) DescriptionFiles() []string { return p.descFiles }
func (p place) Key(name, field string) string {
	return p.name + "." + name + "." + field
}
func (p place) folder(l Layout, name string) string        { return filepath.Join(p.dir(l), name) }
func (p place) hash(l Layout, name string) (string, error) { return dirHash(p.folder(l, name)) }
func (p place) secretPrefix() string                       { return p.noun }
func (p place) Exists(l Layout, name string) bool {
	info, err := os.Stat(p.folder(l, name))
	return err == nil && info.IsDir()
}
func (place) data(Layout, string) string { return "" }
func (place) inUse(*App, string) error   { return nil }
func (place) forget(*App, string) error  { return nil }
func (p place) missing(_ *App, name string, _ []string) error {
	return fmt.Errorf("no %s %q", p.noun, name)
}
func (p place) installFix(name string) string {
	return product.Command + " " + p.name + " add " + name + " --from <folder>/" + p.descFiles[0]
}

func (p place) deleted(_ Layout, name, _ string) string {
	return fmt.Sprintf("Deleted the %s %s.", p.noun, name)
}

var (
	Streams, Apps   Store
	stores          []Store
	installedStores []Store
	promptStore     Store
	storeOfHook     func(h hooks.Hook) Store
	storeOfName     func(l Layout, name string) Store
	automationFiles func(l Layout) hooks.Store
)

func folderLoad[T any](set *programs.Set[T], err error, of func(T) Installation) ([]Installation, []Broken, error) {
	if err != nil {
		return nil, nil, err
	}
	var out []Installation
	for _, x := range set.Items {
		out = append(out, of(x))
	}
	var broken []Broken
	for _, e := range set.Errors {
		broken = append(broken, Broken{Name: e.Name, Path: e.Path, Err: e.Err})
	}
	return out, broken, nil
}

type Broken struct {
	Name string
	Path string
	Err  error
}

func (b Broken) Error() string { return fmt.Sprintf("%s: %v", b.Path, b.Err) }

type loadedStore struct {
	all    []Installation
	broken []Broken
}

func (a *App) forgetInstalls() {
	a.installs.Clear()
	a.appStates.Clear()
}

func (a *App) installed(s Store) ([]Installation, []Broken, error) {
	if !a.perPass {
		return a.loadInstalled(s)
	}
	if v, ok := a.installs.Load(s); ok {
		l := v.(loadedStore)
		return slices.Clone(l.all), slices.Clone(l.broken), nil
	}
	all, broken, err := a.loadInstalled(s)
	if err == nil {
		a.installs.Store(s, loadedStore{all: all, broken: broken})
	}
	return slices.Clone(all), slices.Clone(broken), err
}

func (a *App) loadInstalled(s Store) ([]Installation, []Broken, error) {
	all, broken, err := s.load(a.Layout)
	if err != nil {
		return nil, nil, err
	}
	kept := all[:0]
	for _, x := range all {
		if why := a.takenElsewhere(x.Name(), s); why != "" {
			broken = append(broken, Broken{Name: x.Name(), Path: x.Path(), Err: errors.New(why + ": delete one (neither runs until then)")})
			continue
		}
		kept = append(kept, x)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Name() < kept[j].Name() })
	sort.Slice(broken, func(i, j int) bool { return broken[i].Name < broken[j].Name })
	return kept, broken, nil
}

func (a *App) find(s Store, name string) (Installation, error) {
	all, broken, err := a.installed(s)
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
	return nil, s.missing(a, name, have)
}

func (a *App) installations() ([]Installation, error) {
	var out []Installation
	var first error
	for _, s := range installedStores {
		installations, _, err := a.installed(s)
		if first == nil {
			first = err
		}
		out = append(out, installations...)
	}
	return out, first
}

func (a *App) loaded(s Store, name string) (Installation, *problem.Problem) {
	x, err := a.find(s, name)
	var broken Broken
	switch {
	case err == nil:
		return x, nil
	case !s.Exists(a.Layout, name):
		return nil, &problem.Problem{What: "isn't installed", Fix: s.installFix(name)}
	case errors.As(err, &broken):
		return nil, &problem.Problem{What: "doesn't load: " + broken.Err.Error()}
	}
	return nil, &problem.Problem{What: "doesn't load: " + err.Error()}
}

func (a *App) Installation(s Store, name string) (Installation, error) { return a.find(s, name) }

func (a *App) findInstallation(name string) (Installation, error) {
	for _, s := range stores {
		if s.Exists(a.Layout, name) {
			return a.find(s, name)
		}
	}
	return a.find(installedStores[0], name)
}

func (a *App) takenElsewhere(name string, s Store) string {
	for _, other := range stores {
		if other != s && !sameTree(s, other) && other.Exists(a.Layout, name) {
			return fmt.Sprintf("a %s named %q already exists", other.Noun(), name)
		}
	}
	return ""
}

func sameTree(s, other Store) bool { return s != nil && s.Tree() == other.Tree() }

func (a *App) NameTaken(name string) string { return a.takenElsewhere(name, nil) }

type Deleted struct{ Path, Text string }

func (a *App) Delete(s Store, name string) (Deleted, error) {
	if s.Exists(a.Layout, name) {
		if err := s.inUse(a, name); err != nil {
			return Deleted{}, err
		}
	}
	gone := deletion{store: s, name: name, installations: named(a.Layout, s, name)}
	defer a.forgetInstalls()
	path, err := s.remove(a.Layout, name)
	if err != nil {
		return Deleted{}, err
	}
	d := Deleted{Path: path, Text: s.deleted(a.Layout, name, path)}
	for _, f := range forgetters {
		if err := f.forget(a, gone); err != nil {
			return d, fmt.Errorf("deleted %s, %s: %w", path, f.left, err)
		}
	}
	return d, nil
}

type deletion struct {
	store         Store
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
	forgetOwn = forgetter{left: "but not all it kept", forget: func(a *App, d deletion) error {
		return d.store.forget(a, d.name)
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

func (a *App) setEnabled(s Store, name string, defs []settings.Setting, on bool) error {
	_, err := (settings.Store{Path: a.Layout.Config(), Extra: defs}).Set(s.Key(name, "enabled"), fmt.Sprint(on))
	return err
}

func (l Layout) settingsStore() (st settings.Store, owners map[string]Store, skipped []Broken, err error) {
	st, owners = settings.Store{Path: l.Config()}, map[string]Store{}
	var all []Installation
	for _, s := range installedStores {
		found, broken, err := s.load(l)
		if err != nil {
			return st, owners, nil, err
		}
		all, skipped = append(all, found...), append(skipped, broken...)
	}
	for _, x := range all {
		for _, def := range x.Settings() {
			st.Extra, owners[def.Key] = append(st.Extra, def), x.Store()
		}
	}
	return st, owners, skipped, nil
}

func SecretKey(noun, name, secret string) string { return noun + "/" + name + "/" + secret }

func secretOf(s Store, name string, sec programs.Secret) signin.Secret {
	return signin.Secret{Key: SecretKey(s.secretPrefix(), name, sec.Name), Label: cmp.Or(sec.Prompt, sec.Name)}
}

func named(l Layout, s Store, name string) []Installation {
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
			keys = append(keys, secretOf(d.store, d.name, sec).Key)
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

func dirHash(dir string) (string, error) {
	var lines []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && path != dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		h, err := templates.FileHash(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		lines = append(lines, filepath.ToSlash(rel)+" "+h)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(lines)
	return templates.TextHash(strings.Join(lines, "\n")), nil
}
