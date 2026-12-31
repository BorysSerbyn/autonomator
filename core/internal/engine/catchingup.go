package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func (n *automation) catchesUpOnItsGaps(*App) toOutside {
	if !n.catchesUp() || !n.mayRunByItself() || n.g.disp.Waits(n.name, isACatchUp) {
		return toOutside{}
	}
	for _, gap := range n.toCatchUpOn() {
		if !n.hasNow(func(e *history.Entry) bool { return e.AskedAt != nil && e.Occurrence == gap.Key() }) {
			return toOutside{job: n.jobForGap(gapToRun{gap, n.toldOfGaps().CatchUp.Asked})}
		}
	}
	return toOutside{}
}

func isACatchUp(w dispatch.Work) bool {
	r, is := w.(*automationRun)
	return is && r.gap != nil
}

func (n *automation) jobForGap(gap gapToRun) *dispatch.Job {
	why := gap.occurrence(n.name)
	j := &dispatch.Job{From: dispatch.ByAGap, Why: why, Way: n.way(why)}
	r := n.runFor(why, nil)
	r.gap, r.entry.AskedAt = &gap, &gap.asked
	j.Work = r
	return j
}
