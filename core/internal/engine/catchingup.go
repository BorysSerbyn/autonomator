package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (n *automation) catchesUpOnItsGaps() looper.Job { return n.g.handsOver(n.nextCatchUp()) }

func (n *automation) nextCatchUp() *dispatch.Job {
	asks := n.toldOfGaps().CatchUp
	if asks == nil || !n.mayRunByItself() || n.g.disp.Waits(n.name, isACatchUp) {
		return nil
	}
	asked := n.g.disp.Whys(n.name)
	for _, gap := range n.toCatchUpOn() {
		if !slices.ContainsFunc(asked, func(why occurrence.Actual) bool { return why.CatchesUp() && why.Key() == gap.Key() }) {
			return n.jobForGap(gapToRun{gap, asks.Asked})
		}
	}
	return nil
}

func isACatchUp(w dispatch.Work) bool {
	r, is := w.(*automationRun)
	return is && r.gap != nil
}

func (n *automation) jobForGap(gap gapToRun) *dispatch.Job {
	why := gap.occurrence(n.name)
	j := &dispatch.Job{Why: why, Way: n.way(why)}
	r := n.runFor(why, nil)
	r.gap, r.entry.AskedAt = &gap, &gap.asked
	j.Work = r
	return j
}
