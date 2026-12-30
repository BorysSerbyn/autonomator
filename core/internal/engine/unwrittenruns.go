package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type unwrittenRun struct {
	history.Entry
	with *automationDefinition
}

func (n *automation) history() *runHistory {
	if is := known(n.g, &runHistory{name: n.name}); is != nil {
		return is
	}
	return &runHistory{name: n.name, tending: tending{g: n.g}, runs: archive.Nowhere[history.Entry](errNotInstalled(n.name))}
}

func (n *automation) itsUnwritten() []*unwrittenRun { return n.unwritten.Load().each() }

func (n *automation) hasUnwritten(is func(t *unwrittenRun) bool) bool {
	return slices.ContainsFunc(n.itsUnwritten(), is)
}

func (n *automation) runsNow() (now []*history.Entry) {
	for _, r := range n.itsUnwritten() {
		now = append(now, &r.Entry)
	}
	return now
}

func (g *graph) runsNow() (now []history.Entry) {
	for n := range all[*automation](g) {
		for _, e := range n.runsNow() {
			now = append(now, *e)
		}
	}
	return now
}

func (n *automation) openRun(run runstatus.Run) *unwrittenRun {
	for _, r := range n.itsUnwritten() {
		waited := run.QueuedAt != nil && r.QueuedAt != nil && r.QueuedAt.Equal(*run.QueuedAt)
		if !r.Ended() && (waited || run.OccurrenceID != "" && r.OccurrenceID == run.OccurrenceID) {
			return r
		}
	}
	return nil
}

func (n *automation) notes(e history.Entry, with *automationDefinition) history.Entry {
	e.Hook = n.name
	now := slices.Clone(n.itsUnwritten())
	i := slices.IndexFunc(now, func(r *unwrittenRun) bool { return r.ID == e.ID })
	if was := n.openRun(e.Run); e.ID == "" && was != nil {
		i = slices.Index(now, was)
	}
	if i >= 0 {
		e.ID = now[i].ID
		id, _ := e.Filed()
		e = e.FiledAs(id)
		now[i] = &unwrittenRun{e, cmp.Or(with, now[i].with)}
	} else {
		e = n.history().runs.Named(e, func(id string) bool {
			return n.hasUnwritten(func(r *unwrittenRun) bool { return r.ID == n.name+"/"+id })
		})
		now = append(now, &unwrittenRun{e, with})
	}
	n.hasNow(now)
	return e
}

func (n *automation) hasNow(runs []*unwrittenRun) {
	n.unwritten.Store(new(pointers[*unwrittenRun](runs)))
	if !hasFile(n) {
		n.g.writer.says(change{n.Key(), anyone})
	}
}

func (n *automation) forgetsItWaits(j dispatch.Job) {
	waits := n.openRun(runstatus.Run{QueuedAt: j.QueuedAt, OccurrenceID: j.Why.ID()})
	n.forgetsRuns(func(r *unwrittenRun) bool { return r == waits })
}

func (n *automation) forgetsRuns(these func(t *unwrittenRun) bool) {
	n.hasNow(slices.DeleteFunc(slices.Clone(n.itsUnwritten()), these))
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
	return evaluating.Of2(&n.unwritten, alongLines(&n.lines, (*runHistory).runsRead), latestOf)
}

func latestOf(unwritten *pointers[*unwrittenRun], recorded []runsRead) (is runsRead) {
	for _, r := range recorded {
		is = r
	}
	for _, r := range unwritten.each() {
		if isALastRun(r.Entry) {
			is.last = later(is.last, &r.Run)
			if r.Ended() {
				is.ended = later(is.ended, &r.Run)
			}
		}
		if settlesHowItGoes(r.Entry) {
			is.settled = later(is.settled, &r.Run)
		}
		if r.Result != nil && !r.StartedAt.Before(is.priced.StartedAt) {
			is.priced = r.Entry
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
	return latestOf(n.unwritten.Load(), []runsRead{n.history().read()}).last
}

func (n *automation) ranSince(at time.Time, each func(*history.Entry)) error {
	for _, r := range n.itsUnwritten() {
		if r.Began() && !r.StartedAt.Before(at) {
			each(&r.Entry)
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
	return n.hasUnwritten(func(r *unwrittenRun) bool {
		ran, _ := i.RanIn(&r.Entry)
		return (r.Counted || r.Ended()) && !ran.IsOver()
	})
}

func (n *automation) runsSomethingBut(i todo.Item) bool {
	return n.hasUnwritten(func(r *unwrittenRun) bool { return !r.Ended() && r.Occurrence != i.Key() })
}

func (n *automation) letsGoOfWhatsWritten(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	written := func(r *unwrittenRun) bool { return n.history().hasItsEnd(&r.Entry) }
	if !n.hasUnwritten(written) {
		return nil, nil
	}
	return func(n *automation) error {
		n.forgetsRuns(written)
		return nil
	}, nil
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }
