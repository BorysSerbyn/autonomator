package engine

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"

func (g *graph) stands(h mainloop.Hook) bool {
	of := h.(Hook).of()
	return of == nil || g.exists.At(of.Key()) == of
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

func (c *stuckOrNot) apply(g *graph) error {
	for n := range all[thing](g) {
		for h := range n.itsHooks {
			if h.Name() == c.hook {
				n.tendedBy().seesWhatsStuck()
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
