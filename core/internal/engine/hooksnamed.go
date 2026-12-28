package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func (g *graph) named(name string) *dispatch.Hook {
	is := g.hooksNamed.Load()
	if all := g.exists.All(); is == nil || is.named[name] == nil || len(is.things) != len(all) || &is.things[0] != &all[0] {
		is = &hooksOf{things: all, named: map[string]*dispatch.Hook{}}
		for h := range g.hooks {
			is.named[h.Name()] = h.forTheDispatcher()
		}
		for _, e := range g.evaluated {
			is.named[e.hook.Name()] = e.hook.forTheDispatcher()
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

type stuckOrNot struct{ hook string }

func (c *stuckOrNot) apply(g *graph) error {
	for _, n := range all[thing](g) {
		if slices.ContainsFunc(n.itsHooks(), func(h Hook) bool { return h.Name() == c.hook }) {
			n.tendedBy().seesWhatsStuck()
		}
	}
	return nil
}

func (g *graph) saysStuckOrNot(hook string) {
	if err := g.writer.apply(&stuckOrNot{hook}); err != nil {
		logf("%s: %v", hook, err)
	}
}
