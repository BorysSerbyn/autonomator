package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (is gapsRead) catchesUp() bool { return is.catchingUp != nil }

func (n *automation) asksToCatchUp(*App) task {
	if n.history().cantBeSaved() {
		return task{}
	}
	var evs []occurrence.Observed
	for _, gap := range n.gaps.Taken() {
		if owed, _ := n.stillOwed(gap); owed {
			evs = append(evs, askingToCatchUp(n.name, gap))
		}
	}
	if n.hasCaughtUp() {
		evs = append(evs, askingToCatchUp(n.name, runstatus.Gap{}))
	}
	return n.asksFor(evs)
}

func (n *automation) toCatchUpOn(ctx context.Context, j dispatch.Job) (def *automationDefinition, gap runstatus.Gap, owed bool, unread error) {
	def = n.runnable()
	if def == nil || needsAre(n, actionDependencies(def.Definition), takenIn) != nil {
		_ = n.g.settle(ctx)
		def = n.runnable()
	}
	gap, _ = j.Ask.(runstatus.Gap)
	owed, unread = n.stillOwed(gap)
	switch {
	case ctx.Err() != nil || n.gaps.CatchingUp() == nil || n.history().cantBeSaved():
		return def, gap, false, nil
	case def == nil || n.hasCaughtUp():
		n.endsCatchUp()
		return def, gap, false, nil
	}
	return def, gap, owed, unread
}

func (n *automation) hasCaughtUp() bool {
	c := n.gaps.CatchingUp()
	return c != nil && c.Left == 0
}

func (n *automation) endsCatchUp() {
	if err := n.g.writer.apply(&catchUpEnded{Name: n.name}); err != nil {
		logf("%s: could not record the catch-up's end: %v", n.name, err)
	}
}
