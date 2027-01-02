package engine

import (
	"cmp"
	"context"
)

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	name := ask.occ.Hook()
	_ = g.OnceBuilt(ctx)
	n := g.automation(name)
	if n == nil {
		ask.answer(nil, errNotInstalled(name))
		return
	}
	if !n.isReady() {
		ask.looks, ask.looked = context.WithCancel(ask.ctx)
		g.Going.Go(func() {
			defer ask.looked()
			n.triesFirst(ask.looks)
		})
	}
	heard := g.Heard(ctx, whatsAskedFor.Saying(ask.asked())...)
	if err := heard(ctx); ctx.Err() == nil && (err != nil || !ask.taken) {
		ask.answer(nil, cmp.Or(err, errNotInstalled(name)))
	}
}
