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

func holdWhatTheFilesNeed(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	if err := a.Layout.migratedByNewer(); err != nil {
		logf("daemon: stopping, so that it starts again as the version that converted it, or refuses: %v", err)
		os.Exit(1)
	}
	matched, err := a.matchedInstalls()
	if err != nil {
		logf("templates: matching installs to their templates: %v", err)
	}
	defs, err := a.definitions()
	if err != nil {
		return nil, nil
	}
	h := &holding{defs: defs, names: map[Store][]string{}, pings: map[string]pingKept{}}
	var unread []error
	for _, s := range stores {
		all, broken, err := a.filesOf(s)
		if err != nil {
			unread = append(unread, fmt.Errorf("%s: %w", s.Name(), err))
			h.unread = append(h.unread, s)
			continue
		}
		for _, x := range all {
			h.names[s] = append(h.names[s], x.Name())
			h.needed = append(h.needed, a.needs(x)...)
			if x, ok := x.(*automationInstallation); ok && onPings(x.On) {
				var kept pingKept
				kept.id, kept.unkept = a.pingID(x.Name())
				h.pings[x.Name()] = kept
			}
		}
		for _, b := range broken {
			h.names[s] = append(h.names[s], b.Name)
		}
	}
	migrated := changing(func(g *graph) error {
		if err := a.Layout.migrateOnce(a.Plugins.Secrets, g); err != nil {
			logf("migrating what an earlier version left: %v", err)
		}
		return nil
	})
	var held []string
	for _, names := range h.names {
		held = append(held, names...)
	}
	ms := []Mutation{h, &secretsClaimed{Names: held}, migrated}
	if matched != nil {
		ms = append(ms, matched)
	}
	return ms, errors.Join(unread...)
}

type holding struct {
	defs   definitions
	names  map[Store][]string
	needed Dependencies
	pings  map[string]pingKept
	unread []Store
}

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
	g.mu.Lock()
	g.installing = map[string]bool{}
	g.mu.Unlock()
	for _, held := range alwaysHeld {
		held(g, h.defs)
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
	for name, kept := range h.pings {
		g.hold(Hooks.node(g, name)).(*automation).ping.Store(&kept)
	}
	g.mu.Lock()
	g.installed, g.installing = g.installing, nil
	g.mu.Unlock()
	g.defineAll()
	g.forgetUnreached(g.reached())
	return nil
}

var alwaysHeld []func(g *graph, d definitions)

func (g *graph) reload() error {
	g.app.files.DropAll()
	return g.holdAgain(context.Background())
}

func (g *graph) holdAgain(ctx context.Context) error {
	ms, err := holdWhatTheFilesNeed(ctx, g.app, dispatch.Due{})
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

func (a *App) filesOf(s Store) ([]Installation, []installation.Broken, error) { return a.installed(s) }
