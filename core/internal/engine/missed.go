package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) runsWhatItMissed() looper.Job {
	def := n.whileOn()
	if def == nil || !n.mayRunByItself() || !n.isWithin(def.Config.Rate, time.Now()) {
		return looper.Job{}
	}
	if n.g.disp.HoldsUp(n.name) {
		return looper.Do(func(ctx context.Context) error { n.g.disp.GoesOn(ctx, n.name); return nil })
	}
	missed := n.hasMissed()
	if missed.Empty() || n.g.disp.Waits(n.name, wasMissed) {
		return looper.Job{}
	}
	j := n.jobFor(missed, nil)
	j.Work = j.Work.HeldUp()
	return n.g.handsOver(j)
}

func (n *automation) saysItStillOwes(looper.Turn) (looper.Change[*automation], error) {
	if !n.stillOwesSome() || !n.mayRunByItself() {
		return nil, nil
	}
	return func(w looper.Write, n *automation) error { n.owedLast.Store(w, new(time.Now())); return nil }, nil
}

func wasMissed(w dispatch.Work) bool {
	r, is := w.(*automationRun)
	return is && r.missed
}

func (n *automation) hasMissed() (missed occurrence.Actual) {
	def, times := n.runnable(), n.owes().times
	if def == nil || len(times) == 0 {
		return missed
	}
	at, now, hadItsTurn := times[len(times)-1], occurrence.ByTheClock(time.Now()), n.g.clock().read().hadItsTurn
	if last := n.heldBack.Load(); last != nil {
		hadItsTurn = occurrence.Later(hadItsTurn, *last)
	}
	what := occurrence.At(n.name, occurrence.OnEvent, at)
	_, stale := what.Stale(now, def.Config.Staleness)
	waitsItsTurn := at.After(hadItsTurn) && !at.After(now)
	if stale || waitsItsTurn || n.hasAJobFor(at) {
		return missed
	}
	return what
}
