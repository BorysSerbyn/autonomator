package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) runsWhatItMissed(*App) toOutside {
	missed, def := n.hasMissed(), n.whileOn()
	if missed.Empty() || def == nil || !n.mayRunByItself() || !n.isWithin(def.Config.Rate, time.Now()) || n.g.disp.Waits(n.name, wasMissed) {
		return toOutside{}
	}
	j := n.jobFor(missed, nil)
	j.From, j.Work.(*automationRun).missed = dispatch.ByMissing, true
	return toOutside{job: j}
}

func wasMissed(w dispatch.Work) bool {
	r, is := w.(*automationRun)
	return is && r.missed
}

func (n *automation) mayRunByItself() bool {
	def := n.runnable()
	return !n.g.disp.Stops() && def != nil && n.mayRun(def, false) == nil && n.isReady() && !n.history().cantBeSaved()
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
		heardAt := what.At()
		for _, ev := range what.Observed() {
			heardAt = ev.Heard
		}
		_, stale := what.Stale(now, def.Config.Staleness)
		waitsItsTurn := heardAt.After(hadItsTurn) && !heardAt.After(now)
		if stale || waitsItsTurn || slices.ContainsFunc(asks, func(why occurrence.Actual) bool { return why.Key() == what.Key() }) {
			continue
		}
		return what
	}
	return missed
}
