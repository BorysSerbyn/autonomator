package engine

import (
	"context"
	"errors"
	"fmt"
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

func (g *graph) noticeFiles(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
	c := noticed(g.app, d)
	if c == nil {
		return nil
	}
	if err := submit(Changes{Mutations: []Mutation{c}}); err != nil || !c.All && !slices.Contains(c.Paths, g.app.Layout.Config()) {
		return err
	}
	ms, err := readBackend(ctx, g.app, d)
	return errors.Join(err, submit(Changes{Mutations: ms}))
}

func noticed(a *App, d dispatch.Due) *filesChanged {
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
		return nil
	}
	return c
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

type holding struct{ unread error }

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
	return (&secretsClaimed{Names: names}).apply(g)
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
