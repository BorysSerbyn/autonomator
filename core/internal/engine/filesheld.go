package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
)

const (
	noticingFiles = "notice the files that changed"
	holdingFiles  = "hold what the files need"
)

func noticeFiles(_ context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	c := &filesChanged{All: byHand(d)}
	for _, ev := range d.Occurrence.Observed() {
		path, ok := ev.Data["path"].(string)
		switch {
		case !ok:
			c.All = true
		case !a.files.Holds(path):
			c.Paths = append(c.Paths, path)
		}
	}
	if !c.All && len(c.Paths) == 0 {
		return nil, nil
	}
	return []Mutation{c}, nil
}

type filesChanged struct {
	Paths []string
	All   bool
}

func (c *filesChanged) apply(g *graph) error {
	if c.All {
		g.app.files.DropAll()
	} else {
		g.app.files.Drop(c.Paths...)
	}
	return nil
}

func (c *filesChanged) changed(g *graph) []statustree.Node {
	out := []statustree.Node{g.top()}
	for _, n := range installed[UserDefined](g) {
		in := n.installed()
		dir := filepath.Join(in.store.folder(g.app.Layout), in.name)
		if c.All || slices.ContainsFunc(c.Paths, func(p string) bool { return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator)) }) {
			out = append(out, n)
		}
	}
	return out
}

func (g *graph) holder() *Controller {
	return g.controller(holdingFiles, changeTo(&appNode{}), func(_ context.Context, _ dispatch.Due, submit func(Changes) error) error {
		h := &holding{}
		return errors.Join(submit(Changes{Mutations: []Mutation{h}}), h.unread)
	})
}

type holding struct {
	unread error
	moved  []statustree.Node
}

func (h *holding) changed(*graph) []statustree.Node { return h.moved }

type needing interface {
	needs(a *App) Dependencies
}

func (a *App) needs(x Installation) Dependencies {
	if n, ok := x.(needing); ok {
		return n.needs(a)
	}
	return nil
}

func (h *holding) apply(g *graph) error {
	was := g.shapes()
	a := g.app
	defs, _ := a.definitions()
	named, unread := map[Store][]string{}, map[Store]bool{}
	var needed Dependencies
	var names []string
	var errs []error
	for _, s := range stores {
		all, broken, err := a.filesOf(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Name(), err))
			unread[s] = true
			continue
		}
		for _, x := range all {
			named[s] = append(named[s], x.Name())
			needed = append(needed, a.needs(x)...)
		}
		for _, b := range broken {
			named[s] = append(named[s], b.Name)
		}
		names = append(names, named[s]...)
	}
	h.unread = errors.Join(errs...)
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	for _, held := range alwaysHeld {
		held(g, defs)
	}
	for s, names := range named {
		for _, name := range names {
			g.hold(s.node(g, name))
		}
	}
	for _, n := range installed[UserDefined](g) {
		if unread[n.installed().store] {
			g.hold(n)
		}
	}
	g.nodes(needed)
	g.mu.Lock()
	g.installed, g.installing = g.installing, nil
	g.mu.Unlock()
	g.defineAll()
	g.forgetUnreached(g.reached())
	h.moved = movedBetween(was, g.shapes())
	if k := g.keychain(); k.claimed(names) && !slices.Contains(h.moved, statustree.Node(k)) {
		h.moved = append(h.moved, k)
	}
	return nil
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

var alwaysHeld []func(g *graph, d definitions)

func (g *graph) reload() error {
	g.app.files.DropAll()
	h := &holding{}
	err := errors.Join(g.loop.apply(h), h.unread)
	if err := g.app.Layout.migrateOnce(g.app.Plugins.Secrets, g); err != nil {
		logf("migrating what an earlier version left: %v", err)
	}
	return err
}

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

func (a *App) filesOf(s Store) ([]Installation, []installation.Broken, error) { return a.installed(s) }
