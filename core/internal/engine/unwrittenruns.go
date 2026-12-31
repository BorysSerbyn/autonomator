package engine

import (
	"context"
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

func (n *automation) runsNow() []*history.Entry {
	return slices.Concat(n.itsJobs(), n.unwritten.Load().each())
}

func (n *automation) hasNow(is func(e *history.Entry) bool) bool {
	return slices.ContainsFunc(n.runsNow(), is)
}

func (g *graph) runsNow() (now []history.Entry) {
	for n := range all[*automation](g) {
		for _, e := range n.runsNow() {
			now = append(now, *e)
		}
	}
	return now
}

func (n *automation) named(e history.Entry) history.Entry {
	if e.Hook = n.name; e.ID != "" {
		id, _ := e.Filed()
		return e.FiledAs(id)
	}
	return n.history().runs.Named(e, func(id string) bool {
		return n.hasNow(func(r *history.Entry) bool { return r.ID == n.name+"/"+id })
	})
}

func (n *automation) notes(e history.Entry) history.Entry {
	if r := e.Result; r != nil {
		e.Unpriced = r.Unpriced()
	}
	e = n.named(e)
	n.nowUnwritten(append(slices.Clone(n.unwritten.Load().each()), &e))
	return e
}

func (n *automation) nowUnwritten(ended []*history.Entry) {
	n.unwritten.Store(new(pointers[*history.Entry](ended)))
	n.saysItMayGo()
}

type runsRead struct {
	last, ended, settled *runstatus.Run
	priced               history.Entry
}

func (n *runHistory) read() runsRead {
	priced, _ := n.runs.Newest(func(e history.Entry) bool { return e.Result != nil })
	return runsRead{n.newest(isALastRun), n.newest(func(e history.Entry) bool { return isALastRun(e) && e.Ended() }), n.newest(settlesHowItGoes), priced}
}

func (n *runHistory) runsRead() evaluating.Input[runsRead] {
	return evaluating.State(partOf(n.Key(), theRuns), n.read)
}

func (n *automation) runsRead() evaluating.Input[runsRead] {
	return evaluating.Of3(n.jobsRead(), &n.unwritten, alongLines(&n.lines, (*runHistory).runsRead), func(jobs pointers[*history.Entry], ended *pointers[*history.Entry], recorded []runsRead) runsRead {
		return latestOf(slices.Concat(jobs, ended.each()), recorded)
	})
}

func latestOf(now []*history.Entry, recorded []runsRead) (is runsRead) {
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
	return latestOf(n.runsNow(), []runsRead{n.history().read()}).last
}

func (n *automation) ranSince(at time.Time, each func(*history.Entry)) error {
	for _, r := range n.runsNow() {
		if r.Began() && !r.StartedAt.Before(at) {
			each(r)
		}
	}
	return n.history().runs.Since(at, each)
}

func (n *automation) leftOf(i todo.Item) (left todo.Item, err error) {
	left = i
	err = n.ranSince(i.DueSince(), func(e *history.Entry) { _, left = left.RanIn(e) })
	return left, err
}

func (n *automation) hadItsTurn(i todo.Item) bool {
	left, _ := n.leftOf(i)
	return left.IsOver() || n.hasItsTurn(i)
}

func (n *automation) hasItsTurn(i todo.Item) bool {
	return n.hasNow(func(r *history.Entry) bool {
		ran, _ := i.RanIn(r)
		return (r.Counted || r.Ended()) && !ran.IsOver()
	})
}

func (n *automation) runsSomethingBut(i todo.Item) bool {
	return n.hasNow(func(r *history.Entry) bool { return !r.Ended() && r.Occurrence != i.Key() })
}

func (n *automation) letsGoOfWhatsWritten(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	written := n.history().hasItsEnd
	if !slices.ContainsFunc(n.unwritten.Load().each(), written) {
		return nil, nil
	}
	return func(n *automation) error {
		n.nowUnwritten(slices.DeleteFunc(slices.Clone(n.unwritten.Load().each()), written))
		return nil
	}, nil
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }
