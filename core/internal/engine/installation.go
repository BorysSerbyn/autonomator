package engine

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/files"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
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
	Section() string
}

type Installation interface {
	file
	approval(a *App) (trust.Approval, error)
	secrets() []programs.Secret
	secretPrefix() string
	turnOn(a *App) (TurnOn, error)
}

type Store interface {
	templates.Form
	Name() string
	Exists(a *App, name string) bool
	hash(a *App, name string) (string, error)
	load(a *App) ([]Installation, []installation.Broken, error)
	read(a *App, name string) (Installation, error)
	parse(name, from string, raw []byte) (Installation, error)
	define(ctx context.Context, a *App, x Installation, staged string, replace bool) (Defined, error)
	file(a *App, name string) string
	stage(a *App, x Installation) (string, error)
	write(a *App, x Installation, staged string) (path string, touched []string, err error)
	remove(a *App, name string) (path string, touched []string, err error)
	deleted(a *App, name string) said.Text
	installed(a *App, id, name, path string) said.Text
	missing(a *App, name string, have []string) error
	installFix(name string) said.Text
	inUse(name string, by []DependentFacts) error
	forget(g *graph, name string) (effect, error)
	section(a *App, name string) string
	listed(g *graph) (any, error)
	folder(l Layout) string
	node(g *graph, name string) UserDefined
}

type place struct {
	name, noun string
	descFiles  []string
	dir        func(Layout) string
	required   bool
}

func (p place) Name() string                { return p.name }
func (p place) Noun() string                { return p.noun }
func (p place) Required() bool              { return p.required }
func (p place) DescriptionFiles() []string  { return p.descFiles }
func (p place) folder(l Layout) string      { return p.dir(l) }
func (p place) section(*App, string) string { return p.name }
func (p place) hash(a *App, name string) (string, error) {
	return dirHash(filepath.Join(p.dir(a.Layout), name))
}
func (p place) Exists(a *App, name string) bool {
	names, _ := a.files.Folders(p.dir(a.Layout))
	return slices.Contains(names, name)
}

func (p place) path(l Layout, name string) string {
	return filepath.Join(p.dir(l), name, p.DescriptionFiles()[0])
}

func removeFolder(a *App, p place, name string, remove func(dir, name string) error) (string, []string, error) {
	return p.path(a.Layout, name), []string{filepath.Join(p.dir(a.Layout), name)}, remove(p.dir(a.Layout), name)
}

func (p place) file(a *App, name string) string { return p.path(a.Layout, name) }

func writeFolder[D any](a *App, p place, name string, d D, write func(dir string, d D, staged string) error, staged string) (string, []string, error) {
	return p.path(a.Layout, name), []string{filepath.Join(p.dir(a.Layout), name)}, write(p.dir(a.Layout), d, staged)
}

func (p place) raw(a *App, name string) (path string, raw []byte, err error) {
	path = p.path(a.Layout, name)
	raw, _, err = a.files.Read(path)
	return path, raw, err
}

func (p place) parsed(a *App, name string, parse func(path string, raw []byte) (Installation, error)) (Installation, error) {
	return files.Parsed(a.files, filepath.Join(p.dir(a.Layout), name), p.name, func() (Installation, error) {
		path, raw, err := p.raw(a, name)
		if err != nil {
			return nil, err
		}
		return parse(path, raw)
	})
}

func placeLoad(a *App, s Store) ([]Installation, []installation.Broken, error) {
	names, err := a.files.Folders(s.folder(a.Layout))
	var all []Installation
	var broken []installation.Broken
	for _, name := range names {
		x, err := s.read(a, name)
		if err != nil {
			broken = append(broken, installation.Broken{Name: name, Path: filepath.Join(s.folder(a.Layout), name, s.DescriptionFiles()[0]), Err: err})
			continue
		}
		all = append(all, x)
	}
	return all, broken, err
}

func (a *App) placed(path, what string, at ...*string) error {
	for _, p := range at {
		*p = filepath.Join(filepath.Dir(path), filepath.Base(*p))
		if _, err := a.files.Sum(*p); err != nil {
			return fmt.Errorf("its %s %s is missing: add it again", what, *p)
		}
	}
	return nil
}
func (place) inUse(string, []DependentFacts) error  { return nil }
func (place) forget(*graph, string) (effect, error) { return effect{}, nil }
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

func (a *App) Reread() {
	a.files.DropAll()
	secrets.ReadAgain(a.Plugins.Secrets)
}

func (a *App) installed(s Store) ([]Installation, []installation.Broken, error) {
	all, broken, err := s.load(a)
	return a.unclaimed(s, all, broken, err)
}

type Listed[T any] struct {
	Rows    []T       `json:"rows"`
	Skipped []Skipped `json:"skipped,omitempty"`
}

type Skipped struct {
	Section string    `json:"section"`
	Path    string    `json:"path"`
	Why     said.Text `json:"why"`
}

type listAsked struct{ Store string }

func (q *listAsked) answer(_ context.Context, g *graph) (any, error) {
	return storeNamed(q.Store).listed(g)
}

func listedBy[T any](a *App, s Store) (Listed[T], error) {
	return answered[Listed[T]](a, &listAsked{s.Name()})
}

func listedIn[N UserDefined, T any](g *graph, s Store, row func(n N, x Installation) T) (Listed[T], error) {
	all, broken, err := g.app.installed(s)
	if err != nil {
		return Listed[T]{}, err
	}
	out := Listed[T]{Rows: []T{}}
	for _, b := range broken {
		out.Skipped = append(out.Skipped, Skipped{Section: s.section(g.app, b.Name), Path: b.Path, Why: said.TextOf(b.Err)})
	}
	held := map[string]N{}
	for _, n := range installed[N](g) {
		held[n.Name()] = n
	}
	for _, x := range all {
		if n, ok := held[x.Name()]; ok {
			out.Rows = append(out.Rows, row(n, x))
		}
	}
	return out, nil
}

func (a *App) unclaimed(s Store, all []Installation, broken []installation.Broken, err error) ([]Installation, []installation.Broken, error) {
	if err != nil {
		return nil, nil, err
	}
	kept := all[:0]
	for _, x := range all {
		if why := a.takenElsewhere(x.Name(), s); !why.IsZero() {
			broken = append(broken, installation.Broken{Name: x.Name(), Path: x.Path(), Err: said.Errorf("%s: delete one (neither runs until then)", why)})
			continue
		}
		kept = append(kept, x)
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Name() < kept[j].Name() })
	sort.Slice(broken, func(i, j int) bool { return broken[i].Name < broken[j].Name })
	return kept, broken, nil
}

func (a *App) find(s Store, name string) (Installation, error) {
	if s.Exists(a, name) && a.takenElsewhere(name, s).IsZero() {
		if x, err := s.read(a, name); err == nil {
			return x, nil
		}
	}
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

func (a *App) Delete(s Store, name string) (Deleted, error) {
	c, err := asApplied(a, &deleted{Store: s.Name(), Name: name})
	if err != nil {
		return Deleted{}, err
	}
	if len(c.Left) > 0 {
		err = fmt.Errorf("deleted %s, %s", c.Done.Path, strings.Join(c.Left, "; "))
	}
	return c.Done, err
}

type deleted struct {
	Store, Name string
	Done        Deleted
	Left        []string
}

func (c *deleted) apply(g *graph) (effect, error) {
	a, s := g.app, storeNamed(c.Store)
	gone := deletion{store: s, name: c.Name, section: s.section(a, c.Name), installations: named(a, s, c.Name)}
	for _, f := range forgetters {
		if f.able == nil {
			continue
		}
		if err := f.able(g, gone); err != nil {
			return effect{}, err
		}
	}
	text := s.deleted(a, c.Name)
	path, touched, err := s.remove(a, c.Name)
	a.files.Drop(touched...)
	if err != nil {
		return effect{}, err
	}
	c.Done = Deleted{Path: path, Text: text}
	did := changed(g.top())
	for _, f := range forgetters {
		if f.forget == nil {
			continue
		}
		forgot, err := f.forget(g, gone)
		did = did.and(forgot)
		if err != nil {
			c.Left = append(c.Left, fmt.Sprintf("%s: %v", f.left, err))
		}
	}
	return did, nil
}

type deletion struct {
	store         Store
	name, section string
	installations []Installation
}

type forgetter struct {
	left   string
	able   func(g *graph, d deletion) error
	forget func(g *graph, d deletion) (effect, error)
}

var forgetters []forgetter

var (
	forgetSettings = forgetter{left: "but its settings remain", forget: func(g *graph, d deletion) (effect, error) {
		return g.configWritten(func() error {
			return (settings.Store{Path: g.app.Layout.Config()}).ResetPrefix(settingKey(d.section, d.name, ""))
		})
	}}
	forgetSecrets = forgetter{forget: func(g *graph, d deletion) (effect, error) {
		return (&secretsDropped{Keys: d.secretKeys()}).apply(g)
	}}
	forgetOwn = forgetter{left: "but not all it kept", forget: func(g *graph, d deletion) (effect, error) {
		return d.store.forget(g, d.name)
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
	return err
}

func (l Layout) settingsStore() (st settings.Store, owners map[string]string, skipped []installation.Broken, err error) {
	st, owners = settings.Store{Path: l.Config()}, map[string]string{}
	var all []Installation
	for _, s := range installedStores {
		found, broken, err := s.load(&App{Layout: l, files: files.New()})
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

func named(a *App, s Store, name string) []Installation {
	installations, _, _ := s.load(a)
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
