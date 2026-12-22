package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const takingFilesIn = "take in the files that changed"

type takenIn struct {
	All, Config bool
	Names       []string
	sums        *programs.Checksums
}

func takeFilesIn(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	c := &takenIn{All: byHand(d)}
	for _, ev := range d.Occurrence.Observed() {
		path, ok := ev.Data["path"].(string)
		if !ok {
			c.All = true
			continue
		}
		c.changed(a.Layout, path)
	}
	if !c.All && !c.Config && len(c.Names) == 0 {
		return nil, nil
	}
	c.hash(a.Layout)
	return []Mutation{c}, nil
}

func (c *takenIn) hash(l Layout) {
	c.sums = &programs.Checksums{}
	for _, s := range stores {
		names, _ := s.names(l)
		for _, name := range names {
			if c.takes(name) {
				_, _ = s.read(l, name, c.sums)
			}
		}
	}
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
	c := &takenIn{Config: true, Names: names}
	c.hash(g.app.Layout)
	return g.loop.apply(c)
}

func (c *takenIn) takes(name string) bool { return c.All || slices.Contains(c.Names, name) }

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

type takesSettings interface {
	statustree.Node
	settle() bool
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
	for _, o := range allKept[takesSettings](g) {
		if o.settle() {
			did = append(did, o)
		}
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
	if c.sums == nil {
		c.sums = &programs.Checksums{}
	}
	was := g.shapes()
	did, errs := g.takeDefinitionsIn(c)
	names := g.holdPresent()
	did = append(did, movedBetween(was, g.shapes())...)
	if k := g.keychain(); k.claimed(names) {
		did = append(did, k)
	}
	if len(did) == 0 {
		return effect{}, errs
	}
	return changed(did...), errs
}

func (g *graph) takeDefinitionsIn(c takenIn) (did []statustree.Node, err error) {
	if c.All || c.Config {
		did = g.takeConfigIn()
	}
	l := g.app.Layout
	names, having := map[string]bool{}, map[string][]Store{}
	for _, name := range c.Names {
		names[name] = true
	}
	unread := map[Store]bool{}
	for _, s := range stores {
		found, lerr := s.names(l)
		if lerr != nil {
			err, unread[s] = errors.Join(err, fmt.Errorf("%s: %w", s.Name(), lerr)), true
			found = nil
			for _, o := range allKept[UserDefined](g) {
				if in := o.installed(); in.store == s && hasFile(o) {
					found = append(found, in.name)
				}
			}
		}
		for _, name := range found {
			having[name] = append(having[name], s)
			names[name] = names[name] || c.All
		}
	}
	if c.All {
		g.keepSaved()
		for _, o := range allKept[UserDefined](g) {
			names[o.Name()] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if names[name] {
			did = append(did, g.takeNameIn(name, having[name], unread, c.sums)...)
		}
	}
	return did, err
}

func (g *graph) takeNameIn(name string, having []Store, unread map[Store]bool, sums *programs.Checksums) (did []statustree.Node) {
	l := g.app.Layout
	read, sections := map[Store]Installation{}, map[Store]string{}
	why := map[Store]*unloaded{}
	for _, s := range having {
		sections[s] = s.section()
		if unread[s] {
			continue
		}
		x, err := s.read(l, name, sums)
		if err != nil {
			why[s] = &unloaded{path: s.file(l, name), why: said.TextOf(err)}
			continue
		}
		read[s], sections[s] = x, x.Section()
	}
	for _, s := range stores {
		o := g.keptIn(s, name)
		switch {
		case unread[s], o == nil && !slices.Contains(having, s):
			continue
		case o == nil:
			o = keep(g, s.node(g, name))
		}
		for _, other := range having {
			if other != s && slices.Contains(having, s) {
				read[s], why[s] = nil, &unloaded{path: s.file(l, name), why: said.F("a %s named %q already exists: delete one (neither runs until then)", said.NounOf(sections[other]), name)}
				break
			}
		}
		if o.take(read[s], why[s]) {
			did = append(did, o)
		}
	}
	return did
}

func (g *graph) holdPresent() (names []string) {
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
		if o, ok := n.(UserDefined); ok {
			names = append(names, o.Name())
		}
	}
	g.nodes(needed)
	g.mu.Lock()
	g.installed, g.installing = g.installing, nil
	g.mu.Unlock()
	g.defineAll()
	g.forgetUnreached(g.reached())
	return names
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
