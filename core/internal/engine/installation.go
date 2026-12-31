package engine

import (
	"cmp"
	"context"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type Definition interface {
	Name() string
	Path() string
	Source() string
	Section() string
}

type Installation interface {
	Definition
	Description() string
	Store() Store
	approved() (trust.Approval, error)
	secrets() []programs.Secret
	executables() map[string]string
	turnOn(a *App) (TurnOn, error)
	placed(l Layout, staged string) (Installation, error)
	stage(l Layout) (string, error)
	write(l Layout, staged string) error
	define(ctx context.Context, a *App, how howDefined, log io.Writer) (Defined, error)
	coming(a *App) coming
}

type coming struct {
	Installation
	needs Dependencies
	lacks []problem.Problem
	offer any
	says  func(ctx context.Context, is *statustree.Status, needs []dependsOn) DependencyFacts
}

var notTrustedYet = &problem.Problem{What: said.T("isn't trusted (not trusted yet)"), Severity: problem.Error, Setup: true}

func (x coming) status(below []*statustree.Status) *statustree.Status {
	return statustree.StatusOf(x.Store().node(x.Name()), statustree.Verdict{Untrusted: true, Problems: []problem.Problem{*notTrustedYet}, Offers: &statustree.Offer{Of: x.offer}}, below)
}

type howDefined struct {
	Staged     string
	Replace    bool
	Unapproved bool
}

type fileStore interface {
	Name() string
	key(name string) string
	section() string
	sharesNames() bool
	folder(l Layout) string
	names(l Layout) ([]string, error)
	onDisk(l Layout) func(name string) (string, error)
	watched(l Layout) []string
	file(l Layout, name string) string
	read(l Layout, name string) (Definition, error)
	remove(l Layout, name string) error
	node(name string) definedByFile
	installFix(name string) said.Text
	inUse(g *graph, name string) error
	missing(a *App, name string, have []string) error
	deleted(a *App, o definedByFile) said.Text
}

type Store interface {
	fileStore
	Noun() string
	secretPrefix() string
	installedBeforeRecords() bool
	parse(name, from string, raw []byte) (Installation, error)
	installed(a *App, id string, x Installation) said.Text
}

type place struct {
	name, noun    string
	descFiles     []string
	dir           func(Layout) string
	required      bool
	shared        bool
	listedAlone   bool
	beforeRecords bool
}

func (p place) Name() string                 { return p.name }
func (p place) Noun() string                 { return p.noun }
func (p place) Required() bool               { return p.required }
func (p place) ListedAlone() bool            { return p.listedAlone }
func (p place) installedBeforeRecords() bool { return p.beforeRecords }
func (p place) DescriptionFiles() []string   { return p.descFiles }
func (p place) key(name string) string       { return p.noun + ":" + name }
func (p place) sharesNames() bool            { return p.shared }
func (p place) section() string              { return p.name }
func (p place) secretPrefix() string         { return p.noun }
func (p place) folder(l Layout) string       { return p.dir(l) }

func (p place) names(l Layout) ([]string, error) { return programs.Folders(p.dir(l)) }

func (p place) onDisk(l Layout) func(name string) (string, error) {
	return func(name string) (string, error) {
		return programs.FolderOnDisk(filepath.Join(p.dir(l), name), programs.PathsIn)
	}
}

func (p place) watched(l Layout) []string { return []string{p.dir(l)} }

func (p place) file(l Layout, name string) string {
	return filepath.Join(p.dir(l), name, p.DescriptionFiles()[0])
}

func (place) inUse(*graph, string) error { return nil }
func (p place) missing(_ *App, name string, _ []string) error {
	return said.Errorf("no %s %q", said.NounOf(p.name), name)
}
func (p place) installFix(name string) said.Text {
	return said.T(said.CmdFrom(p.name, p.noun, "add", name))
}

func (p place) deleted(_ *App, o definedByFile) said.Text {
	return said.T("Deleted the ", said.NounOf(p.name), " "+o.Name()+".")
}

func (p place) installed(_ *App, id string, x Installation) said.Text {
	return said.F("Installed %s as the %s %q (%s), not trusted.\nTrust it: %s", id, said.NounOf(p.name), x.Name(), x.Path(), said.Cmd(p.name, "trust", x.Name()))
}

func formOf(s Store) templates.Form { return s.(templates.Form) }

func bringsWhatItUses(t *templates.Template, p programs.Program) {
	for _, d := range p.Dependencies {
		switch {
		case d.App != "":
			t.Brings(formOf(Apps), d.App)
		case d.Dataset != "":
			t.Brings(formOf(Datasets), d.Dataset)
		}
	}
}

var (
	Streams, Apps, Plugins, Datasets Store
	stores                           []Store
	Remotes, Providers               fileStore
	fileStores                       []fileStore
	promptStore                      templates.Form
)

func namesakes(s fileStore) []fileStore {
	if !s.sharesNames() {
		return []fileStore{s}
	}
	return slices.DeleteFunc(slices.Clone(fileStores), func(other fileStore) bool { return !other.sharesNames() })
}

type Listed[T any] struct {
	Rows   []T                   `json:"rows"`
	Broken []installation.Broken `json:"broken,omitempty"`
}

func notLoaded(o needsTrust) []installation.Broken {
	if b := o.fromFile().brokenAs(o.fromFile().unloaded.Load()); b != nil {
		return []installation.Broken{*b}
	}
	return nil
}

func (f *FromFile) brokenAs(why *unloaded) *installation.Broken {
	if why == nil {
		return nil
	}
	return &installation.Broken{Name: f.name, Path: why.path, Why: f.notLoadingAs(why, false).What}
}

func brokenOf(o definedByFile) *installation.Broken {
	if u := o.fromFile().unloaded.Load(); u != nil {
		return &installation.Broken{Name: o.Name(), Path: u.path, Why: u.why}
	}
	return nil
}

func (a *App) find(s Store, name string) (Installation, error) {
	_, x, err := a.graph.installationIn(s, name)
	return x, err
}

type Defined struct {
	Path       string         `json:"path"`
	Warning    said.Text      `json:"warning"`
	Text       said.Text      `json:"text"`
	Enabled    bool           `json:"enabled"`
	Untrusted  said.Text      `json:"untrusted"`
	Unheard    []Unheard      `json:"unheard,omitempty"`
	Undeclared bool           `json:"undeclared,omitempty"`
	Trial      *plugins.Trial `json:"trial,omitempty"`
}

type Unheard struct{ Hook, Why string }

func fileStoreNamed(name string) fileStore {
	for _, s := range fileStores {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func storeNamed(name string) Store {
	for _, s := range stores {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func SecretKey(noun, name, secret string) string { return noun + "/" + name + "/" + secret }

func secretOf(s Store, name string, sec programs.Secret) signin.Secret {
	return signin.Secret{Key: SecretKey(s.secretPrefix(), name, sec.Name), Label: cmp.Or(sec.Prompt, sec.Name)}
}

func contentsOf(x Installation) string {
	source, executables := templates.TextHash(x.Source()), x.executables()
	if len(executables) == 0 {
		return source
	}
	files := map[string]string{filepath.Base(x.Path()): source}
	for path, sum := range executables {
		name, err := filepath.Rel(filepath.Dir(x.Path()), path)
		if err != nil {
			name = path
		}
		files[filepath.ToSlash(name)] = templates.HashOf(sum)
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
	return hashOfFolder(dir, func(name string) bool { return strings.HasPrefix(name, ".") })
}

func hashOfFolder(dir string, without func(name string) bool) (string, error) {
	files, err := hashesIn(dir, without)
	if err != nil {
		return "", err
	}
	return hashOfFiles(files), nil
}

func everyFile(string) (without bool) { return false }

func hashesIn(dir string, without func(name string) bool) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != dir && without(d.Name()) {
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
	return files, err
}
