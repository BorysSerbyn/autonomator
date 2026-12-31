package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (n *automation) history() *runHistory {
	if is := known(n.g, &runHistory{name: n.name}); is != nil {
		return is
	}
	return &runHistory{name: n.name, tending: tending{g: n.g}, runs: archive.Nowhere[history.Entry](errNotInstalled(n.name))}
}

const theJobs = "jobs"

func (n *automation) itsJobs() pointers[*history.Entry] { return n.g.disp.Shown(n.name) }

func (n *automation) jobsRead() evaluating.Input[pointers[*history.Entry]] {
	return evaluating.State(partOf(n.Key(), theJobs), n.itsJobs)
}

func (n *automation) saysItsJobsChanged() {
	n.g.writer.says(change{partOf(n.Key(), theJobs), whoeverNamesIt})
	n.saysItMayGo()
}

func (n *automation) saysItMayGo() {
	if !hasFile(n) {
		n.g.writer.says(change{n.Key(), anyone})
	}
}

func (n *automation) hasNow(is func(e *history.Entry) bool) bool {
	return slices.ContainsFunc(n.itsJobs(), is)
}

func (g *graph) runsNow() (now []history.Entry) {
	for n := range all[*automation](g) {
		for _, e := range n.itsJobs() {
			now = append(now, *e)
		}
	}
	return now
}

type runsRead struct {
	last, ended, settled *runstatus.Run
	priced               history.Entry
	gaps                 history.Gaps
}

func (n *runHistory) read() runsRead {
	priced, _ := n.runs.Newest(func(e history.Entry) bool { return e.Result != nil })
	return runsRead{n.newest(isALastRun), n.newest(func(e history.Entry) bool { return isALastRun(e) && e.Ended() }), n.newest(settlesHowItGoes), priced, history.Gaps{}}
}

func (n *runHistory) runsRead() evaluating.Input[runsRead] {
	return evaluating.Of2(evaluating.State(partOf(n.Key(), theRuns), n.read), &n.gaps, func(is runsRead, gaps *history.Gaps) runsRead {
		if gaps != nil {
			is.gaps = *gaps
		}
		return is
	})
}

func (n *automation) runsRead() evaluating.Input[runsRead] {
	return evaluating.Of2(n.jobsRead(), alongLines(&n.lines, (*runHistory).runsRead), latestOf)
}

func latestOf(now pointers[*history.Entry], recorded []runsRead) (is runsRead) {
	for _, r := range recorded {
		is = r
	}
	for _, r := range now {
		if isALastRun(*r) {
			is.last = later(is.last, &r.Run)
			if r.Ended() {
				is.ended = later(is.ended, &r.Run)
			}
		}
		if settlesHowItGoes(*r) {
			is.settled = later(is.settled, &r.Run)
		}
		if r.Result != nil && !r.StartedAt.Before(is.priced.StartedAt) {
			is.priced = *r
		}
	}
	return is
}

func later(than, run *runstatus.Run) *runstatus.Run {
	if than == nil || run.ID == than.ID || !run.StartedAt.Before(than.StartedAt) {
		return run
	}
	return than
}

func (n *automation) lastRun() *runstatus.Run {
	return latestOf(n.itsJobs(), []runsRead{n.history().read()}).last
}

func (n *automation) ranSince(at time.Time, each func(*history.Entry)) error {
	return n.history().runs.Since(at, each)
}

func (n *automation) leftOf(i todo.Item) (left todo.Item, err error) {
	left = i
	err = n.ranSince(i.DueSince(), func(e *history.Entry) { left = left.After(e) })
	return left, err
}

func (n *automation) hadItsTurn(i todo.Item) bool {
	left, _ := n.leftOf(i)
	return left.IsOver()
}

func (n *automation) runsSomethingBut(i todo.Item) bool {
	return n.hasNow(func(r *history.Entry) bool { return !r.Ended() && r.Occurrence != i.Key() })
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }

func (n *runHistory) newestTime(since time.Time) (last, began time.Time, err error) {
	last = since
	err = n.runs.Back(func() time.Time { return last }, func(e *history.Entry) {
		if isATimesRun(*e) && e.For.After(last) {
			last, began = *e.For, e.StartedAt
		}
	})
	return last, began, err
}

func (n *automation) ranAmongTheLatest(_ time.Time, each func(*history.Entry)) error {
	n.history().runs.EachKept(each)
	return nil
}
