package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (p *pipeline) catchUp(ctx context.Context) {
	for _, n := range installed[*automation](p.a.graph) {
		if n.gaps.CatchingUp() == nil || !p.catching(n.name) {
			continue
		}
		if !p.offerGap(ctx, n) {
			p.caughtUpOne(n.name)
		}
	}
}

func (p *pipeline) catching(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inCatchUp[name] {
		return false
	}
	p.inCatchUp[name] = true
	return true
}

func (p *pipeline) caughtUpOne(name string) {
	p.mu.Lock()
	delete(p.inCatchUp, name)
	p.mu.Unlock()
	p.wake.poke()
}

func (p *pipeline) offerGap(ctx context.Context, n *automation) bool {
	g := p.a.graph
	take, act := n.gaps.Taken(), n.action.Load()
	if len(take) == 0 || act == nil {
		if err := g.loop.apply(&caughtUp{Name: n.name}); err != nil {
			logf("%s: could not record the catch-up's end: %v", n.name, err)
		}
		return false
	}
	gap := take[0]
	occ, err := act.x.trigger.recall(g.app, n.name, gap)
	if err != nil {
		logf("%s: %s failed: %v", n.name, gap.Occurrence, err)
		now := time.Now()
		run := taskOutcome(now, now, err)
		run.Hook, run.Origin, run.Occurrence, run.For = n.name, occurrence.CatchUp, gap.Occurrence, &gap.At
		fileRun(g.app, history.Entry{Run: run})
		return false
	}
	p.disp.Submit(ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: !act.c.Queued})
	return true
}
