package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

func (g *graph) stands(h sequencer.Hook) bool {
	of := whatHas(h)
	return of == nil || g.exists.At(of.Key()) == of
}

func (g *graph) standsNoMore(h sequencer.Hook) bool { return !g.stands(h) }

func whatHas(h sequencer.Hook) statustree.Node {
	return h.(interface{ of() statustree.Node }).of()
}

func (g *graph) hooks(yield func(Hook) bool) {
	for n := range all[thing](g) {
		for h := range n.itsHooks {
			if !yield(h) {
				return
			}
		}
	}
}

type stuckOrNot struct{ hook string }

func (c *stuckOrNot) apply(w state.Write, g *graph) error {
	for n := range all[thing](g) {
		for h := range n.itsHooks {
			if h.Name() == c.hook {
				n.tendedBy().seesWhatsStuck(w)
			}
		}
	}
	return nil
}

func (g *graph) saysStuckOrNot(hook string) {
	if err := g.writer.apply(&stuckOrNot{hook}); err != nil {
		logf("%s: %v", hook, err)
	}
}
