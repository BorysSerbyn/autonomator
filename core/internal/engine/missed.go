package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) runsWhatItMissed() looper.Job {
	def := n.whileOn()
	if def == nil || !n.mayRunByItself() || !n.isWithin(def.Config.Rate, time.Now()) {
		return looper.Job{}
	}
	if goesOn := n.g.queue.GoesOn(n.Key()); !goesOn.IsNone() {
		return goesOn
	}
	missed := n.hasMissed()
	if missed.Empty() || n.hasWaiting(wasMissed) {
		return looper.Job{}
	}
	return n.runForMissed(missed).asAJob()
}

func (n *automation) saysItStillOwes(looper.Turn) (looper.Change[*automation], error) {
	if !n.stillOwesSome() || !n.mayRunByItself() {
		return nil, nil
	}
	return func(w looper.Write, n *automation) error { n.owedLast.Store(w, new(time.Now())); return nil }, nil
}

func wasMissed(w itsWork) bool {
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
