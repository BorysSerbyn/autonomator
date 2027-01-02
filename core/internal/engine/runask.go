package engine

import (
	"cmp"
	"context"
)

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	name := ask.occ.Hook()
	_ = g.OnceBuilt(ctx)
	heard := g.Heard(ctx, whatsAskedFor.Saying(ask.asked())...)
	if err := heard(ctx); err != nil || ask.run == nil {
		ask.answer(nil, cmp.Or(err, context.Cause(ctx), errNotInstalled(name)))
		return
	}
	n := ask.run.n
	context.AfterFunc(ask.ctx, func() { g.queue.Stops(context.Background(), ask.run.name, context.Cause(ask.ctx)) })
	if j, _ := n.jobNamed(ask.run.name); j.Held == "" {
		ask.begins()
		return
	}
	g.Going.Go(func() {
		n.triesFirst(ask.ctx)
		if err := g.apply(&givesUp{ask.run}); err != nil {
			logf("%s: %v", name, err)
		}
		ask.begins()
	})
}
