package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const workingOutTheStatus = "work out the status"

func statusChanged() dispatch.Job {
	return dispatch.Job{Why: occurrence.Of(workingOutTheStatus, occurrence.OnEvent)}
}

func (g *graph) worksOutTheStatusBy(judge func() error) {
	way := func(occurrence.Actual) dispatch.Way { return dispatch.Way{Turn: dispatch.Showing, Merges: true} }
	g.status = dispatch.NewHook(workingOutTheStatus, way, func(context.Context, dispatch.Job) error { return judge() })
}

func (g *graph) named(name string) *dispatch.Hook {
	if name == workingOutTheStatus {
		return g.status
	}
	is := g.hooksNamed.Load()
	if all := g.exists.All(); is == nil || is.named[name] == nil || len(is.things) != len(all) || &is.things[0] != &all[0] {
		is = &hooksOf{things: all, named: map[string]*dispatch.Hook{}}
		for h := range g.hooks {
			is.named[h.Name()] = h.forTheDispatcher()
		}
		g.hooksNamed.Store(is)
	}
	return is.named[name]
}

func (g *graph) hooks(yield func(Hook) bool) {
	for _, n := range all[thing](g) {
		for _, h := range n.itsHooks() {
			if !yield(h) {
				return
			}
		}
	}
}

type hookHangs struct {
	hook string
	does bool
}

func (c *hookHangs) apply(g *graph) error {
	for _, n := range all[thing](g) {
		t := n.tendedBy()
		if !slices.ContainsFunc(t.hooks, func(h appHook) bool { return h.Name() == c.hook }) {
			continue
		}
		var hang []string
		for _, h := range t.hooks {
			if h.Name() == c.hook && c.does || h.Name() != c.hook && t.hangs(h.Name()) {
				hang = append(hang, h.Name())
			}
		}
		return t.hanging.holds(hang)
	}
	return nil
}

func (g *graph) hangs(hook string, does bool) {
	if err := g.writer.apply(&hookHangs{hook, does}); err != nil {
		logf("%s: %v", hook, err)
	}
}
