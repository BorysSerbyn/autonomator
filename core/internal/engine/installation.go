package engine

import (
	"cmp"
	"context"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type Installation interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() Store
	Section() string
	approved() (trust.Approval, error)
	secrets() []programs.Secret
	executables() map[string]string
	secretPrefix() string
	turnOn(a *App) (TurnOn, error)
}

type Store interface {
	templates.Form
	Name() string
	key(name string) string
	section() string
	folder(l Layout) string
	named(rel string) (name string, all bool)
	names(l Layout) ([]string, error)
	read(l Layout, name string) (Installation, error)
	placed(l Layout, x Installation, staged string) (Installation, error)
	onDisk(l Layout, name string) (string, error)
	file(l Layout, name string) string
	parse(name, from string, raw []byte) (Installation, error)
	stage(l Layout, x Installation) (string, error)
	write(l Layout, x Installation, staged string) error
	remove(l Layout, name string) error
	node(g *graph, name string) UserDefined
	define(ctx context.Context, a *App, x Installation, staged string, replace bool) (Defined, error)
	deleted(a *App, o UserDefined) said.Text
	installed(a *App, id string, x Installation) said.Text
	missing(a *App, name string, have []string) error
	installFix(name string) said.Text
	inUse(name string, by []DependentFacts) error
	forget(g *graph, name string) (effect, error)
}

type place struct {
	name, noun string
	descFiles  []string
	dir        func(Layout) string
	required   bool
}

func (p place) Name() string               { return p.name }
func (p place) Noun() string               { return p.noun }
func (p place) Required() bool             { return p.required }
func (p place) DescriptionFiles() []string { return p.descFiles }
func (p place) key(name string) string     { return p.noun + ":" + name }
func (p place) section() string            { return p.name }
func (p place) folder(l Layout) string     { return p.dir(l) }

func (p place) named(rel string) (name string, all bool) {
	name, _, _ = strings.Cut(rel, string(filepath.Separator))
	if strings.HasPrefix(name, ".") {
		return "", rel == "."
	}
	return name, false
}

func (p place) names(l Layout) ([]string, error) { return programs.Folders(p.dir(l)) }

func (p place) onDisk(l Layout, name string) (string, error) {
	return programs.FolderOnDisk(filepath.Join(p.dir(l), name))
}

func (p place) file(l Layout, name string) string {
	return filepath.Join(p.dir(l), name, p.DescriptionFiles()[0])
}

func (place) inUse(string, []DependentFacts) error  { return nil }
func (place) forget(*graph, string) (effect, error) { return effect{}, nil }
func (p place) missing(_ *App, name string, _ []string) error {
	return said.Errorf("no %s %q", said.NounOf(p.name), name)
}
func (p place) installFix(name string) said.Text {
	return said.T(said.CmdFrom(p.name, p.noun, "add", name))
}

func (p place) deleted(_ *App, o UserDefined) said.Text {
	return said.T("Deleted the ", said.NounOf(p.name), " "+o.Name()+".")
}

func (p place) installed(_ *App, id string, x Installation) said.Text {
	return said.F("Installed %s as the %s %q (%s), not trusted.\nTrust it: %s", id, said.NounOf(p.name), x.Name(), x.Path(), said.Cmd(p.name, "trust", x.Name()))
}

func settingKey(section, name, field string) string { return section + "." + name + "." + field }

var (
	Streams, Apps   Store
	stores          []Store
	installedStores []Store
	promptStore     Store
)

func (a *App) Reread() { secrets.ReadAgain(a.Plugins.Secrets) }

type Listed[T any] struct {
	Rows   []T                   `json:"rows"`
	Broken []installation.Broken `json:"broken,omitempty"`
}

func listedIn[N UserDefined, T any](g *graph, row func(N, Installation) T) (any, error) {
	out := Listed[T]{Rows: []T{}}
	for _, n := range installed[N](g) {
		if x := n.defined(); x != nil {
			out.Rows = append(out.Rows, row(n, x))
		} else {
			out.Broken = append(out.Broken, notLoaded(n)...)
		}
	}
	return out, nil
}

func notLoaded(o UserDefined) []installation.Broken {
	b := brokenOf(o)
	if b == nil {
		return nil
	}
	b.Why = o.installed().notLoading(false).What
	return []installation.Broken{*b}
}

func brokenOf(o UserDefined) *installation.Broken {
	if u := o.installed().unloaded.Load(); u != nil {
		return &installation.Broken{Name: o.Name(), Path: u.path, Why: u.why}
	}
	return nil
}

func (a *App) find(s Store, name string) (Installation, error) {
	if o := a.graph.at(s, name); o != nil {
		if x := o.defined(); x != nil {
			return x, nil
		}
		if b := brokenOf(o); b != nil {
			return nil, *b
		}
	}
	var have []string
	for _, o := range installed[UserDefined](a.graph) {
		if o.installed().store == s && o.defined() != nil {
			have = append(have, o.Name())
		}
	}
	return nil, s.missing(a, name, have)
}

type Defined struct {
	Path       string    `json:"path"`
	Warning    said.Text `json:"warning"`
	Text       said.Text `json:"text"`
	Enabled    bool      `json:"enabled"`
	Untrusted  said.Text `json:"untrusted"`
	LeftBehind []string  `json:"leftBehind,omitempty"`
	Unheard    []Unheard `json:"unheard,omitempty"`
	Undeclared bool      `json:"undeclared,omitempty"`
}

type Unheard struct{ Hook, Why string }

func storeNamed(name string) Store {
	for _, s := range stores {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func (g *graph) nameTaken(name string) said.Text {
	if g.installedOwner(name) == nil {
		return said.Text{}
	}
	return said.F("a %s named %q already exists", said.NounOf(g.sectionOf(name)), name)
}

func (g *graph) sectionOf(name string) string {
	o := g.installedOwner(name)
	if o == nil {
		return ""
	}
	if x := o.defined(); x != nil {
		return x.Section()
	}
	return o.installed().store.section()
}

func SecretKey(noun, name, secret string) string { return noun + "/" + name + "/" + secret }

func secretOf(prefix, name string, sec programs.Secret) signin.Secret {
	return signin.Secret{Key: SecretKey(prefix, name, sec.Name), Label: cmp.Or(sec.Prompt, sec.Name)}
}

func contentsOf(x Installation) string {
	source, executables := templates.TextHash(x.Source()), x.executables()
	if len(executables) == 0 {
		return source
	}
	files := map[string]string{filepath.Base(x.Path()): source}
	for path, sum := range executables {
		files[filepath.Base(path)] = templates.HashOf(sum)
	}
	return hashOfFiles(files)
}

func hashOfFiles(files map[string]string) string {
	var lines []string
	for name, hash := range files {
		lines = append(lines, name+" "+hash)
	}
	sort.Strings(lines)
	return templates.TextHash(strings.Join(lines, "\n"))
}

func contentsAt(path string) (string, error) {
	if filepath.Ext(path) == prompts.Ext {
		return templates.FileHash(path)
	}
	return dirHash(filepath.Dir(path))
}

func dirHash(dir string) (string, error) {
	files := map[string]string{}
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
		files[filepath.ToSlash(rel)] = h
		return nil
	})
	if err != nil {
		return "", err
	}
	return hashOfFiles(files), nil
}
