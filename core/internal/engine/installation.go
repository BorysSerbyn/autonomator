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

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

type file interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() Store
	Section() string
}

type Installation interface {
	file
	approval(a *App) (trust.Approval, error)
	Dependencies(a *App) Dependencies
	secrets() []programs.Secret
	secretPrefix() string
	turnOn(a *App) (TurnOn, error)
}

type Store interface {
	templates.Form
	Name() string
	Exists(a *App, name string) bool
	hash(a *App, name string) (string, error)
	load(l Layout) ([]Installation, []Broken, error)
	writer(w userfiles.Writers) userfiles.Writer
	add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error)
	deleted(a *App, name string) said.Text
	installed(a *App, id, name, path string) said.Text
	missing(a *App, name string, have []string) error
	installFix(name string) said.Text
	inUse(a *App, name string) error
	forget(a *App, name string) error
	section(a *App, name string) string
	folder(l Layout) string
	holder(g *graph, name string) owner
}

type place struct {
	name, noun string
	descFiles  func(userfiles.Readers) []string
	dir        func(Layout) string
	required   bool
}

func (p place) Name() string                { return p.name }
func (p place) Noun() string                { return p.noun }
func (p place) Required() bool              { return p.required }
func (p place) DescriptionFiles() []string  { return p.descFiles(read) }
func (p place) folder(l Layout) string      { return p.dir(l) }
func (p place) section(*App, string) string { return p.name }
func (p place) hash(a *App, name string) (string, error) {
	return dirHash(filepath.Join(p.dir(a.Layout), name))
}
func (p place) Exists(a *App, name string) bool {
	info, err := os.Stat(filepath.Join(p.dir(a.Layout), name))
	return err == nil && info.IsDir()
}
func (place) inUse(*App, string) error  { return nil }
func (place) forget(*App, string) error { return nil }
func (p place) missing(_ *App, name string, _ []string) error {
	return said.Errorf("no %s %q", said.NounOf(p.name), name)
}
func (p place) installFix(name string) said.Text {
	return said.T(said.CmdFrom(p.name, p.noun, "add", name))
}

func (p place) deleted(_ *App, name string) said.Text {
	return said.T("Deleted the ", said.NounOf(p.name), " "+name+".")
}

func (p place) installed(_ *App, id, name, path string) said.Text {
	return said.F("Installed %s as the %s %q (%s), not trusted.\nTrust it: %s", id, said.NounOf(p.name), name, path, said.Cmd(p.name, "trust", name))
}

func settingKey(section, name, field string) string { return section + "." + name + "." + field }

var (
	Streams, Apps   Store
	stores          []Store
	installedStores []Store
	promptStore     Store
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
	Name   string
	Path   string
	Err    error
	stored hooks.Stored
}

func (b Broken) Section() string { return b.stored.Section }

func (b Broken) Error() string { return fmt.Sprintf("%s: %v", b.Path, b.Err) }

type listing struct {
	all    []Installation
	broken []Broken
}

func (a *App) read() {
	for _, s := range stores {
		if all, broken, err := a.loadInstalled(s); err == nil {
			a.listings.Store(s, listing{all: all, broken: broken})
		}
	}
	if saved, err := (settings.Store{Path: a.Layout.Config()}).Saved(); err == nil {
		a.settings.Store(&saved)
	}
}

func (a *App) forgetReading() {
	a.listings.Clear()
	a.settings.Store(nil)
}

func (a *App) Reread() {
	a.forgetReading()
	secrets.ReadAgain(a.Plugins.Secrets)
}

func (a *App) installed(s Store) ([]Installation, []Broken, error) {
	if l, ok := a.listings.Load(s); ok {
		return slices.Clone(l.(listing).all), slices.Clone(l.(listing).broken), nil
	}
	return a.loadInstalled(s)
}

func (a *App) loadInstalled(s Store) ([]Installation, []Broken, error) {
	all, broken, err := s.load(a.Layout)
	if err != nil {
		return nil, nil, err
	}
	kept := all[:0]
	for _, x := range all {
		if why := a.takenElsewhere(x.Name(), s); !why.IsZero() {
			broken = append(broken, Broken{Name: x.Name(), Path: x.Path(), Err: said.Errorf("%s: delete one (neither runs until then)", why)})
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
	case !s.Exists(a, name):
		return nil, &problem.Problem{What: said.T("isn't installed"), Fix: s.installFix(name), Severity: problem.Error}
	case errors.As(err, &broken):
		return nil, &problem.Problem{What: said.T("doesn't load: ", said.TextOf(broken.Err)), Severity: problem.Error}
	}
	return nil, &problem.Problem{What: said.T("doesn't load: ", said.TextOf(err)), Severity: problem.Error}
}

func (a *App) Installation(s Store, name string) (Installation, error) { return a.find(s, name) }

func (a *App) findInstallation(name string) (Installation, error) {
	for _, s := range stores {
		if s.Exists(a, name) {
			return a.find(s, name)
		}
	}
	return a.find(installedStores[0], name)
}

func (a *App) pathOf(name string) string {
	x, err := a.findInstallation(name)
	if err != nil {
		return ""
	}
	return x.Path()
}

func (a *App) SectionOf(name string) string {
	for _, s := range installedStores {
		if s.Exists(a, name) {
			return s.section(a, name)
		}
	}
	return ""
}

func (a *App) takenElsewhere(name string, s Store) said.Text {
	for _, other := range stores {
		if other != s && other.Exists(a, name) {
			return said.F("a %s named %q already exists", said.NounOf(other.section(a, name)), name)
		}
	}
	return said.Text{}
}

func (a *App) NameTaken(name string) said.Text { return a.takenElsewhere(name, nil) }

type Deleted struct {
	Path string
	Text said.Text
}

func (a *App) Delete(w userfiles.Writers, s Store, name string) (Deleted, error) {
	for _, f := range forgetters {
		if f.able == nil {
			continue
		}
		if err := f.able(a); err != nil {
			return Deleted{}, err
		}
	}
	if s.Exists(a, name) {
		if err := s.inUse(a, name); err != nil {
			return Deleted{}, err
		}
	}
	gone := deletion{store: s, name: name, section: s.section(a, name), installations: named(a.Layout, s, name)}
	text := s.deleted(a, name)
	defer a.Reread()
	path, err := s.writer(w).Delete(s.folder(a.Layout), name)
	if err != nil {
		return Deleted{}, err
	}
	d := Deleted{Path: path, Text: text}
	for _, f := range forgetters {
		if err := f.forget(a, gone); err != nil {
			return d, fmt.Errorf("deleted %s, %s: %w", path, f.left, err)
		}
	}
	return d, nil
}

type deletion struct {
	store         Store
	name, section string
	installations []Installation
}

type forgetter struct {
	left   string
	able   func(a *App) error
	forget func(a *App, d deletion) error
}

var forgetters []forgetter

var (
	forgetSettings = forgetter{left: "but its settings remain", forget: func(a *App, d deletion) error {
		return (settings.Store{Path: a.Layout.Config()}).ResetPrefix(settingKey(d.section, d.name, ""))
	}}
	forgetSecrets = forgetter{left: "but not its secrets", forget: func(a *App, d deletion) error {
		return a.deleteSecrets(d.secretKeys())
	}}
	forgetOwn = forgetter{left: "but not all it kept", forget: func(a *App, d deletion) error {
		return d.store.forget(a, d.name)
	}}
)

func (a *App) Enabled(x Installation) (bool, error) {
	vals, err := a.settingsWith(x.Settings()).Values()
	if err != nil {
		return false, err
	}
	return vals.Bool(settingKey(x.Section(), x.Name(), "enabled")), nil
}

func (a *App) setEnabled(section, name string, defs []settings.Setting, on bool) error {
	_, err := (settings.Store{Path: a.Layout.Config(), Extra: defs}).Set(settingKey(section, name, "enabled"), fmt.Sprint(on))
	a.Reread()
	return err
}

func (l Layout) settingsStore() (st settings.Store, owners map[string]string, skipped []Broken, err error) {
	st, owners = settings.Store{Path: l.Config()}, map[string]string{}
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
			st.Extra, owners[def.Key] = append(st.Extra, def), x.Section()
		}
	}
	return st, owners, skipped, nil
}

func SecretKey(noun, name, secret string) string { return noun + "/" + name + "/" + secret }

func secretOf(prefix, name string, sec programs.Secret) signin.Secret {
	return signin.Secret{Key: SecretKey(prefix, name, sec.Name), Label: cmp.Or(sec.Prompt, sec.Name)}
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
			keys = append(keys, secretOf(x.secretPrefix(), d.name, sec).Key)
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

func (a *App) storeHaving(name string) Store {
	for _, s := range stores {
		if s.Exists(a, name) {
			return s
		}
	}
	return nil
}

var alwaysHeld []func(g *graph)

func (g *graph) install() {
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.installed, g.installing = g.installing, nil
		g.mu.Unlock()
	}()
	for _, held := range alwaysHeld {
		held(g)
	}
	for _, s := range stores {
		all, broken, err := g.current().installed(s)
		if err != nil {
			logf("%s: %v", s.Name(), err)
		}
		for _, x := range all {
			s.holder(g, x.Name())
		}
		for _, b := range broken {
			s.holder(g, b.Name)
		}
	}
}

func (g *graph) owner(name string) (owner, error) {
	s := g.current().storeHaving(name)
	if s == nil {
		a := g.current()
		a.forgetReading()
		g.loading.Lock()
		g.install()
		g.loading.Unlock()
		s = a.storeHaving(name)
	}
	if s == nil {
		return nil, fmt.Errorf("nothing named %q is installed", name)
	}
	return s.holder(g, name), nil
}
