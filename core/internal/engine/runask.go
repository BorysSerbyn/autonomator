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
	g.Going.Go(func() {
		if j, _ := n.jobNamed(ask.job); j.Held != "" {
			n.triesFirst(ask.ctx)
			if err := g.apply(&givesUp{name, ask.job}); err != nil {
				logf("%s: %v", name, err)
			}
		}
		if g.Until(ask.ctx, func() bool { return n.showsItsRun(ask.job) }) == nil {
			ask.begins()
		}
	})
}

func (n *automation) showsItsRun(job string) bool {
	j, is := n.jobNamed(job)
	waitsForAnApp := j.Is.line != nil && j.Is.line.Reason != ""
	return is && (j.Standing == looper.IsRunning || j.HasntStarted() && j.Held == "" && (!j.HasItsTurn() || waitsForAnApp))
}
