package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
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

func noticeFiles(_ context.Context, _ *App, d dispatch.Due) ([]Mutation, error) {
	c := &filesChanged{All: byHand(d)}
	for _, ev := range d.Occurrence.Observed() {
		path, ok := ev.Data["path"].(string)
		if !ok {
			c.All = true
		}
		c.Paths = append(c.Paths, path)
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

func holdWhatTheFilesNeed(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	if err := a.Layout.migratedByNewer(); err != nil {
		logf("daemon: stopping, so that it starts again as the version that converted it, or refuses: %v", err)
		os.Exit(1)
	}
	if err := a.RecordMatchedInstalls(); err != nil {
		logf("templates: matching installs to their templates: %v", err)
	}
	defs, err := a.definitions()
	if err != nil {
		return []Mutation{&configRead{Err: err.Error()}}, nil
	}
	h := &holding{defs: defs, names: map[Store][]string{}, hooks: map[string]*listing{}}
	var unread []error
	for _, s := range stores {
		all, broken, err := a.filesOf(s)
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", s.Name(), err))
			h.unread = append(h.unread, s)
			continue
		}
		for _, x := range all {
			h.add(s, x.Name(), &listing{x: x})
			if st, ok := x.(*stream); ok {
				h.needed = append(h.needed, programDependencies(st.Name(), st.Program)...)
			}
		}
		for _, b := range broken {
			h.add(s, b.Name, &listing{broken: &b})
		}
	}
	migrated := changing(func(g *graph) error {
		if err := a.Layout.migrateOnce(a.Plugins.Secrets, g); err != nil {
			logf("migrating what an earlier version left: %v", err)
		}
		return nil
	})
	return []Mutation{&configRead{}, h, migrated}, errors.Join(unread...)
}

type holding struct {
	defs   definitions
	names  map[Store][]string
	hooks  map[string]*listing
	needed Dependencies
	unread []Store
}

func (h *holding) add(s Store, name string, l *listing) {
	if s == Hooks {
		h.hooks[name] = l
		return
	}
	h.names[s] = append(h.names[s], name)
}

func (h *holding) apply(g *graph) error {
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	g.config().settings.Store(&h.defs.settings)
	for _, held := range alwaysHeld {
		held(g, h.defs)
	}
	for name, l := range h.hooks {
		n, ok := known(g, &automation{Installed: Installed{store: Hooks, name: name}})
		if !ok {
			n = g.newAutomation(name)
		}
		n.listed.Store(l)
		g.hold(n)
	}
	for s, names := range h.names {
		for _, name := range names {
			g.hold(s.node(g, name))
		}
	}
	for _, n := range installed[UserDefined](g) {
		if slices.Contains(h.unread, n.installed().store) {
			g.hold(n)
		}
	}
	g.nodes(h.needed)
	for _, n := range allKept[*automation](g) {
		if !g.installing[n.Key()] {
			n.listed.Store(nil)
		}
	}
	g.mu.Lock()
	g.installed, g.installing = g.installing, nil
	g.mu.Unlock()
	g.defineAll()
	g.forgetUnreached(g.reached())
	return nil
}

type configRead struct{ Err string }

func (c *configRead) apply(g *graph) error {
	g.config().unreadable.Store(&c.Err)
	return nil
}

func (c *configRead) changed(g *graph) []statustree.Node { return []statustree.Node{g.config()} }

func (c *configRead) unchanged(g *graph) bool {
	was := g.config().unreadable.Load()
	return was != nil && *was == c.Err
}

var alwaysHeld []func(g *graph, d definitions)

func (g *graph) reload() error {
	g.app.files.DropAll()
	ms, err := holdWhatTheFilesNeed(context.Background(), g.app, dispatch.Due{})
	return errors.Join(err, g.loop.apply(ms...))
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

func (a *App) filesOf(s Store) ([]Installation, []installation.Broken, error) {
	if hs, ok := s.(*hookStore); ok {
		all, broken, err := hs.onDisk(a)
		return a.unclaimed(s, all, broken, err)
	}
	return a.installed(s)
}
