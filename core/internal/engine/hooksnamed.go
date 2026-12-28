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

type hookStuck struct {
	hook string
	is   bool
}

func (c *hookStuck) apply(g *graph) error {
	for _, n := range all[thing](g) {
		t := n.tendedBy()
		if !slices.ContainsFunc(t.hooks, func(h appHook) bool { return h.Name() == c.hook }) {
			continue
		}
		var stuck []string
		for _, h := range t.hooks {
			if h.Name() == c.hook && c.is || h.Name() != c.hook && isAmong(h.Name(), t.stuck.Load()) {
				stuck = append(stuck, h.Name())
			}
		}
		return t.stuck.holds(stuck)
	}
	return nil
}

func (g *graph) saysStuck(hook string, is bool) {
	if err := g.writer.apply(&hookStuck{hook, is}); err != nil {
		logf("%s: %v", hook, err)
	}
}
