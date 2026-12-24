package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type takenIn struct {
	All, Config bool
	Names       []string
	read        filesRead
	unlisted    error
}

type filesRead map[string]map[Store]fileRead

type fileRead struct {
	onDisk string
	x      Installation
	why    *unloaded
}

func (l Layout) read(s Store, name string) (fileRead, error) {
	there, err := s.onDisk(l, name)
	if err != nil || there == "" {
		return fileRead{}, err
	}
	r := fileRead{onDisk: there}
	x, unread := s.read(l, name)
	if unread == nil {
		r.x = x
		return r, nil
	}
	path := s.file(l, name)
	source, _ := os.ReadFile(path)
	contents, _ := contentsAt(path)
	r.why = &unloaded{path: path, why: said.TextOf(unread), source: string(source), contents: contents}
	return r, nil
}

func (l Layout) readFor(c takenIn) *takenIn {
	c.read = filesRead{}
	for _, s := range stores {
		names, err := c.Names, error(nil)
		if c.All {
			names, err = s.names(l)
			c.unlisted = errors.Join(c.unlisted, err)
		}
		for _, name := range names {
			if c.read[name] == nil {
				c.read[name] = map[Store]fileRead{}
			}
			if r, err := l.read(s, name); err == nil {
				c.read[name][s] = r
			}
		}
	}
	return &c
}

func (c *takenIn) of(l Layout, s Store, name string) (fileRead, error) {
	r := c.read[name][s]
	if now, err := s.onDisk(l, name); err != nil || now == r.onDisk {
		return r, err
	}
	return l.read(s, name)
}

func (g *graph) behind() []*Hook {
	var out []*Hook
	for _, n := range allKept[takesItsFile](g) {
		if v := n.versions(); v.behind() {
			out = append(out, v.taker)
		}
	}
	return out
}

func whenBehind(v *fileVersions, c takenIn) mutating {
	return func(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
		if !v.behind() {
			return nil, nil
		}
		return []Mutation{a.Layout.readFor(c)}, nil
	}
}

type fileSeen struct {
	of      func(g *graph) takesItsFile
	version string
}

func (c *fileSeen) apply(g *graph) (effect, error) {
	n := c.of(g)
	n.versions().seen.Store(&c.version)
	return fileNoticed(n), nil
}

func noticeFiles(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	c := takenIn{All: byHand(d)}
	for _, ev := range d.Occurrence.Observed() {
		paths, ok := ev.Data["paths"].([]any)
		c.All = c.All || !ok
		for _, path := range paths {
			c.changed(a.Layout, fmt.Sprint(path))
		}
	}
	var seen []Mutation
	var errs []error
	if c.All || c.Config {
		version, err := programs.OnDisk(a.Layout.Config())
		errs = append(errs, err)
		if n := a.graph.config(); err == nil && !n.hasSeen(version) {
			seen = append(seen, &fileSeen{of: func(*graph) takesItsFile { return n }, version: version})
		}
	}
	for _, s := range stores {
		names, err := c.namesIn(a, s)
		errs = append(errs, err)
		for _, name := range names {
			version, err := s.onDisk(a.Layout, name)
			o := a.graph.keptIn(s, name)
			if errs = append(errs, err); err != nil || o == nil && version == "" || o != nil && o.versions().hasSeen(version) {
				continue
			}
			seen = append(seen, &fileSeen{of: func(g *graph) takesItsFile { return g.thingIn(s, name) }, version: version})
		}
	}
	return seen, errors.Join(errs...)
}

func (c takenIn) namesIn(a *App, s Store) ([]string, error) {
	if !c.All {
		return c.Names, nil
	}
	names, err := s.names(a.Layout)
	for _, o := range allKept[UserDefined](a.graph) {
		if o.installed().store == s && !slices.Contains(names, o.Name()) {
			names = append(names, o.Name())
		}
	}
	return names, err
}

func (g *graph) thingIn(s Store, name string) UserDefined {
	if o := g.keptIn(s, name); o != nil {
		return o
	}
	return keep(g, s.node(g, name))
}

func (g *graph) takeInNow(name string) error {
	took := g.takeNamesInNow(name)
	var needed []string
	for _, o := range allKept[UserDefined](g) {
		if o.Name() != name {
			continue
		}
		for _, n := range needsBelow(o) {
			if x, ok := n.to.(UserDefined); ok {
				needed = append(needed, x.Name())
			}
		}
	}
	if len(needed) > 0 {
		took = errors.Join(took, g.takeNamesInNow(needed...))
	}
	return took
}

func (g *graph) takeNamesInNow(names ...string) error {
	return g.loop.apply(g.app.Layout.readFor(takenIn{Config: true, Names: names}))
}

func (c *takenIn) changed(l Layout, path string) {
	if path == l.Config() {
		c.Config = true
		return
	}
	for _, s := range stores {
		rel, err := filepath.Rel(s.folder(l), path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		name, all := s.named(rel)
		if c.All = c.All || all; name != "" && !slices.Contains(c.Names, name) {
			c.Names = append(c.Names, name)
		}
	}
}

type section interface {
	take(g *graph, c *configRead) []statustree.Node
}

var sections []section

func (g *graph) takeConfigIn() (did []statustree.Node) {
	n := keep(g, &configFile{})
	now, moved := n.takeIn(g.app.Layout.Config())
	if !moved {
		return nil
	}
	did = append(did, n)
	for _, s := range sections {
		did = append(did, s.take(g, now)...)
	}
	return did
}

func (g *graph) configWritten(write func() error) (effect, error) {
	err := write()
	did, unread := g.takeIn(takenIn{Config: true})
	return did, errors.Join(err, unread)
}

func (a *App) writesConfig(w func() error) error {
	if a.graph == nil {
		return errors.New("only the daemon writes the config file")
	}
	return a.change(configWrite(w))
}

type configWrite func() error

func (w configWrite) apply(g *graph) (effect, error) { return g.configWritten(w) }

func (c *takenIn) apply(g *graph) (effect, error) { return g.takeIn(*c) }

func (g *graph) takeIn(c takenIn) (effect, error) {
	was := g.shapes()
	did, errs := g.takeDefinitionsIn(c)
	g.holdPresent()
	linked := movedBetween(was, g.shapes())
	if len(did)+len(linked) == 0 {
		return effect{}, errs
	}
	return redefined(did...).and(changed(linked...)), errs
}

func (g *graph) takeDefinitionsIn(c takenIn) (did []statustree.Node, err error) {
	if c.All || c.Config {
		did = g.takeConfigIn()
	}
	names := slices.Clone(c.Names)
	if c.All {
		g.keepSaved()
		names = slices.AppendSeq(names, maps.Keys(c.read))
		for _, o := range allKept[UserDefined](g) {
			names = append(names, o.Name())
		}
	}
	slices.Sort(names)
	err = c.unlisted
	for _, name := range slices.Compact(names) {
		took, unread := g.takeNameIn(name, c)
		did, err = append(did, took...), errors.Join(err, unread)
	}
	return did, err
}

func (g *graph) takeNameIn(name string, c takenIn) (did []statustree.Node, err error) {
	l := g.app.Layout
	read := map[Store]fileRead{}
	var having []Store
	for _, s := range stores {
		r, unread := c.of(l, s, name)
		if unread != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", s.Name(), unread))
			continue
		}
		if read[s] = r; r.onDisk != "" {
			having = append(having, s)
		}
	}
	for _, s := range stores {
		r, known := read[s]
		o := g.keptIn(s, name)
		if !known || o == nil && r.onDisk == "" {
			continue
		}
		o = g.thingIn(s, name)
		o.versions().took(r.onDisk)
		if i := slices.IndexFunc(having, func(other Store) bool { return other != s }); i >= 0 && r.onDisk != "" {
			taken := having[i].section()
			if x := read[having[i]].x; x != nil {
				taken = x.Section()
			}
			r.x, r.why = nil, &unloaded{path: s.file(l, name), why: said.F("a %s named %q already exists: delete one (neither runs until then)", said.NounOf(taken), name)}
		}
		if o.take(r.x, r.why) {
			did = append(did, o)
		}
	}
	return did, err
}

func (g *graph) holdPresent() {
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	for _, held := range alwaysHeld {
		held(g)
	}
	var needed Dependencies
	for _, n := range allKept[fromAFile](g) {
		if !n.present() {
			continue
		}
		g.hold(n)
		needed = append(needed, n.needs()...)
	}
	g.nodes(needed)
	g.mu.Lock()
	g.installed, g.installing = g.installing, nil
	g.mu.Unlock()
	g.defineAll()
	g.forgetUnreached(g.reached())
}

type shape struct {
	node      statustree.Node
	installed bool
	below     []string
}

func (g *graph) shapes() map[string]shape {
	g.mu.Lock()
	kept, installed := maps.Clone(g.kept), maps.Clone(g.installed)
	g.mu.Unlock()
	out := make(map[string]shape, len(kept))
	for key, n := range kept {
		s := shape{node: n, installed: installed[key]}
		if l, ok := n.(linked); ok {
			for _, e := range l.edges() {
				s.below = append(s.below, fmt.Sprintf("%s off=%t", e.to.Key(), e.off))
			}
		} else {
			for _, b := range n.Below() {
				s.below = append(s.below, b.Key())
			}
		}
		out[key] = s
	}
	return out
}

func movedBetween(was, is map[string]shape) []statustree.Node {
	var out []statustree.Node
	for _, key := range slices.Sorted(maps.Keys(is)) {
		if w, ok := was[key]; !ok || w.node != is[key].node || w.installed != is[key].installed || !slices.Equal(w.below, is[key].below) {
			out = append(out, is[key].node)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(was)) {
		if _, ok := is[key]; !ok {
			out = append(out, was[key].node)
		}
	}
	return slices.DeleteFunc(out, func(n statustree.Node) bool { _, app := n.(*appNode); return app })
}

var alwaysHeld []func(g *graph)

func (g *graph) reached() map[string]bool {
	out := map[string]bool{}
	var heads []edge
	for _, n := range installed[linked](g) {
		heads = append(heads, n.edges()...)
	}
	for _, n := range needsOf(heads) {
		out[n.to.Key()] = true
	}
	return out
}
