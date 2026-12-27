package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) catchesUp() bool { return n.gaps.CatchingUp() != nil }

func (n *automation) asksToCatchUp(*App) task {
	var evs []occurrence.Observed
	for _, gap := range n.gaps.Taken() {
		evs = append(evs, asking(aCatchUp, gap.Occurrence, n.name, gap.At, theGap, gap))
	}
	if len(evs) == 0 {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		n.g.heard(ctx, whatsAskedFor, evs...)
		return nil
	}}
}

func (n *automation) toCatchUpOn(ctx context.Context, j dispatch.Job) (def *automationDefinition, occ occurrence.Actual, still bool) {
	def = n.runnable()
	if def == nil || n.g.needsAre(actionDependencies(def.Definition), statustree.TakenIn) != nil {
		_ = n.g.settle(ctx)
		def = n.runnable()
	}
	taken := n.gaps.Taken()
	i := slices.IndexFunc(taken, func(g runstatus.Gap) bool { return g.Occurrence == what[runstatus.Gap](j, theGap).Occurrence })
	if ctx.Err() != nil || i < 0 {
		return def, occ, false
	}
	if def == nil {
		n.endsCatchUp()
		return def, occ, false
	}
	occ, err := recall(n.g.app, def.Definition, taken[i])
	if err != nil {
		logf("%s: %s failed: %v", n.name, taken[i].Occurrence, err)
		now := time.Now()
		run := taskOutcome(now, now, err)
		run.Hook, run.Origin, run.Occurrence, run.For = n.name, occurrence.CatchUp, taken[i].Occurrence, &taken[i].At
		fileRun(n.g.app, history.Entry{Run: run})
	}
	return def, occ, err == nil
}

func (n *automation) endsCatchUp() {
	if err := n.g.writer.apply(&catchUpEnded{Name: n.name}); err != nil {
		logf("%s: could not record the catch-up's end: %v", n.name, err)
	}
}
