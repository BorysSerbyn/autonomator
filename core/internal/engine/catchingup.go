package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (n *automation) catchesUpOnItsGaps() looper.Job {
	asks := n.toldOfGaps().CatchUp
	if asks == nil || !n.mayRunByItself() || n.hasWaiting(isACatchUp) {
		return looper.Job{}
	}
	jobs := n.jobs()
	for _, gap := range n.toCatchUpOn() {
		if !slices.ContainsFunc(jobs, func(j itsJob) bool { return j.Why.CatchesUp() && j.Why.Key() == gap.Key() }) {
			return n.runForGap(gapToRun{gap, asks.Asked}).asAJob()
		}
	}
	return looper.Job{}
}

func isACatchUp(w itsWork) bool {
	r, is := w.(*automationRun)
	return is && r.gap != nil
}

func (n *automation) runForGap(gap gapToRun) *automationRun {
	r := n.runFor(gap.occurrence(n.name), nil)
	r.gap, r.entry.AskedAt = &gap, &gap.asked
	return r
}
