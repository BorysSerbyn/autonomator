package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	inUse(name string, by []DependentFacts) error
	forget(a *App, name string) error
	section(a *App, name string) string
	folder(l Layout) string
	node(g *graph, name string) owner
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
func (place) inUse(string, []DependentFacts) error { return nil }
func (place) forget(*App, string) error            { return nil }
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
	builtInStreams  []streams.Stream
)

func builtIn(name string) (streams.Stream, bool) {
	i := slices.IndexFunc(builtInStreams, func(s streams.Stream) bool { return s.Name == name })
	if i < 0 {
		return streams.Stream{}, false
	}
	return builtInStreams[i], true
}

func folderLoad[T any](set *programs.Set[T], err error, of func(T) Installation) ([]Installation, []Broken, error) {
	if err != nil {
		return nil, nil, err
	}
	var out []Installation
	for _, x := range set.Items {
		out = append(out, of(x))
	}
	var broken []Broken
	for _, b := range set.Broken {
		broken = append(broken, Broken{Broken: b})
	}
	return out, broken, nil
}

type Broken struct {
	installation.Broken
	stored hooks.Stored
}

func (b Broken) Section() string { return b.stored.Section }

type listing struct {
	store  Store
	x      Installation
	broken *Broken
}

func (a *App) readSettings() {
	if saved, err := (settings.Store{Path: a.Layout.Config()}).Saved(); err == nil {
		a.settings.Store(&saved)
	}
}

func (a *App) Reread() {
	secrets.ReadAgain(a.Plugins.Secrets)
	if a.graph != nil {
		_ = a.graph.changed(context.Background())
	}
}

func (a *App) installed(s Store) ([]Installation, []Broken, error) {
	if a.graph != nil {
		all, broken := a.graph.listed(s)
		return all, broken, nil
	}
	return a.loadInstalled(s)
}

func (g *graph) listed(s Store) ([]Installation, []Broken) {
	var all []Installation
	var broken []Broken
	for _, o := range installed[owner](g) {
		switch l := o.own().listed.Load(); {
		case l == nil || l.store != s:
		case l.broken != nil:
			broken = append(broken, *l.broken)
		default:
			all = append(all, l.x)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name() < all[j].Name() })
	sort.Slice(broken, func(i, j int) bool { return broken[i].Name < broken[j].Name })
	return all, broken
}

func (a *App) loadInstalled(s Store) ([]Installation, []Broken, error) {
	all, broken, err := s.load(a.Layout)
	if err != nil {
		return nil, nil, err
	}
	kept := all[:0]
	for _, x := range all {
		var why said.Text
		_, builtInName := builtIn(x.Name())
		switch taken := a.takenElsewhere(x.Name(), s); {
		case builtInName:
			why = said.T(x.Name() + " is a stream built into the app: delete this one, which never runs")
		case !taken.IsZero():
			why = said.T(taken, ": delete one (neither runs until then)")
		}
		if !why.IsZero() {
			broken = append(broken, Broken{Broken: installation.Broken{Name: x.Name(), Path: x.Path(), Err: &said.Error{Text: why}}})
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

func (g *graph) loaded(o owner, st Store) (*listing, *problem.Problem) {
	switch l := o.own().listed.Load(); {
	case l != nil && l.broken != nil:
		return l, &problem.Problem{What: said.T("doesn't load: ", said.TextOf(l.broken.Err)), Severity: problem.Error}
	case l != nil:
		return l, nil
	case !st.Exists(g.current(), o.Name()):
		return nil, &problem.Problem{What: said.T("isn't installed"), Fix: st.installFix(o.Name()), Severity: problem.Error}
	}
	return nil, notLoaded()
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

func (a *App) NameTaken(name string) said.Text {
	if _, ok := builtIn(name); ok {
		return said.T(name + " is a stream built into the app")
	}
	return a.takenElsewhere(name, nil)
}

type Deleted struct {
	Path string
	Text said.Text
}

func (a *App) Delete(w userfiles.Writers, s Store, name string) (Deleted, error) {
	gone := deletion{store: s, name: name, section: s.section(a, name), installations: named(a.Layout, s, name)}
	for _, f := range forgetters {
		if f.able == nil {
			continue
		}
		if err := f.able(a, gone); err != nil {
			return Deleted{}, err
		}
	}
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
	able   func(a *App, d deletion) error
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

func (g *graph) install() error {
	var listed []owner
	var unread []error
	list := func(o owner, l *listing) {
		o, _ = known(g, o)
		o.own().listed.Store(l)
		listed = append(listed, o)
	}
	for _, s := range stores {
		all, broken, err := g.current().loadInstalled(s)
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", s.Name(), err))
			for _, o := range installed[owner](g) {
				if l := o.own().listed.Load(); l != nil && l.store == s {
					listed = append(listed, o)
				}
			}
		}
		for _, x := range all {
			list(s.node(g, x.Name()), &listing{store: s, x: x})
		}
		for _, b := range broken {
			list(s.node(g, b.Name), &listing{store: s, broken: &b})
		}
	}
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
	for _, o := range listed {
		g.hold(o)
	}
	for _, o := range allKept[owner](g) {
		if !g.installing[o.Key()] {
			o.own().listed.Store(nil)
		}
	}
	return errors.Join(unread...)
}

func (g *graph) forget(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, n := range g.kept {
		if _, ok := n.(owner); ok && n.Name() == name {
			g.drop(key)
		}
	}
}

type owner interface {
	statustree.Node
	own() *installationState
}

type installationState struct {
	listed   atomic.Pointer[listing]
	trusted  atomic.Pointer[trust.Record]
	approved atomic.Pointer[approved]

	pausedPastRate atomic.Pointer[said.Text]
}

type approved struct {
	ap  trust.Approval
	err error
	fix said.Text
}

type savedInstallation struct {
	Trust          *trust.Record `json:"trust,omitempty"`
	PausedPastRate *said.Text    `json:"pausedPastRate,omitempty"`
}

func (s *installationState) own() *installationState { return s }

func (s *installationState) saved() any {
	v := savedInstallation{Trust: s.trusted.Load(), PausedPastRate: s.pausedPastRate.Load()}
	if v.Trust == nil && v.PausedPastRate == nil {
		return nil
	}
	return v
}

func (s *installationState) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedInstallation](states, key)
	s.trusted.Store(v.Trust)
	s.pausedPastRate.Store(v.PausedPastRate)
	return err
}
