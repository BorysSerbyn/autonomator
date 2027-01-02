package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (n *automation) catchesUpOnItsGaps() looper.Job {
	asks, def := n.toldOfGaps().CatchUp, n.runnable()
	if asks == nil || def == nil || n.mayRun(def, false) != nil || n.g.Stops() {
		return looper.Job{}
	}
	return n.g.queue.Job(func(w looper.Write) error {
		jobs, left := n.jobs(), n.toCatchUpOn()
		if slices.ContainsFunc(jobs, isACatchUp) || len(left) == 0 {
			return nil
		}
		r := n.runFor(nil)
		r.gap, r.entry.AskedAt = &gapToRun{left[0], asks.Asked}, &asks.Asked
		n.queues(w, r, left[0].occurrence(n.name), n.holdsUp(r))
		return nil
	})
}

func isACatchUp(j itsJob) bool {
	r := runIn(j)
	return r != nil && r.gap != nil
}
