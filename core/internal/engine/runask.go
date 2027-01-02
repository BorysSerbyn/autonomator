package engine

import (
	"cmp"
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	name := ask.occ.Hook()
	_ = g.OnceBuilt(ctx)
	heard := g.Heard(ctx, whatsAskedFor.Saying(ask.asked())...)
	if err := heard(ctx); err != nil || ask.job == "" {
		ask.answer(nil, cmp.Or(err, context.Cause(ctx), errNotInstalled(name)))
		return
	}
	n := g.automation(name)
	if n == nil {
		return
	}
	context.AfterFunc(ask.ctx, func() { g.queue.Stops(context.Background(), ask.job, context.Cause(ask.ctx)) })
	if j, _ := n.jobNamed(ask.job); j.Held == "" {
		n.saysItBegins(ask)
		return
	}
	g.Going.Go(func() {
		n.triesFirst(ask.ctx)
		if err := g.apply(&givesUp{name, ask.job}); err != nil {
			logf("%s: %v", name, err)
		}
		n.saysItBegins(ask)
	})
}

func (n *automation) saysItBegins(ask *runAsk) {
	if j, is := n.jobNamed(ask.job); is && j.Standing != looper.IsOver {
		ask.begins()
	}
}
