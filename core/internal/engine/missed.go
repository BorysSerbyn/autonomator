package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) runsWhatItMissed(*App) toOutside {
	missed, def := n.hasMissed(), n.whileOn()
	if missed.Empty() || def == nil || !n.mayRunByItself() || !n.isWithin(def.Config.Rate, time.Now()) || n.g.disp.Waits(n.name, wasMissed) {
		return toOutside{}
	}
	j := n.jobFor(missed, nil)
	j.Work.(*automationRun).missed = true
	return toOutside{job: j}
}

func (n *automation) saysItStillOwes(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if !n.stillOwesSome() || !n.mayRunByItself() {
		return nil, nil
	}
	return func(w state.Write, n *automation) error { n.owedLast.Store(w, new(time.Now())); return nil }, nil
}

func wasMissed(w dispatch.Work) bool {
	r, is := w.(*automationRun)
	return is && r.missed
}

func (n *automation) hasMissed() (missed occurrence.Actual) {
	def := n.runnable()
	if def == nil {
		return missed
	}
	asks, hadItsTurn := n.asksToRun(), n.g.clock().read().hadItsTurn
	if def.Config.Batch && len(asks) > 0 {
		return missed
	}
	is, now := n.owes(), occurrence.ByTheClock(time.Now())
	for _, what := range is.each(n.name, false) {
		heardAt, hadIt := what.At(), false
		for _, ev := range what.Observed() {
			heardAt, hadIt = ev.Heard, slices.ContainsFunc(n.history().heldUp(), ev.Is)
		}
		_, stale := what.Stale(now, def.Config.Staleness)
		waitsItsTurn := !hadIt && heardAt.After(hadItsTurn) && !heardAt.After(now)
		if stale || waitsItsTurn || slices.ContainsFunc(asks, func(why occurrence.Actual) bool { return why.Key() == what.Key() }) {
			continue
		}
		return what
	}
	return missed
}
