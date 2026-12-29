package engine

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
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
	return &runHistory{name: n.name, tending: tending{g: n.g}, runs: archive.InMemory(archive.Keep[history.Entry]{})}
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
	for _, n := range all[*automation](g) {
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
	last   *runstatus.Run
	priced history.Entry
}

func (n *runHistory) read() runsRead {
	priced, _ := n.runs.Newest(func(e history.Entry) bool { return e.Result != nil })
	return runsRead{n.lastRun(), priced}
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
		if isALastRun(r.Entry) && (is.last == nil || r.ID == is.last.ID || !r.StartedAt.Before(is.last.StartedAt)) {
			is.last = &r.Run
		}
		if r.Result != nil && !r.StartedAt.Before(is.priced.StartedAt) {
			is.priced = r.Entry
		}
	}
	return is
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

type whatsLeft struct {
	waited, left waits.Run
	since        time.Time
	due          bool
	by           []runstatus.Run
}

func whatsLeftOf(waiting []waits.Run, ran func(since time.Time, each func(*history.Entry)) error) (all []whatsLeft, err error) {
	if len(waiting) == 0 {
		return nil, nil
	}
	since := waiting[0].Earliest()
	for _, r := range waiting {
		is := whatsLeft{waited: r, left: r, since: r.Earliest(), due: true}
		all, since = append(all, is), occurrence.Earlier(since, is.since)
	}
	return all, ran(since, func(e *history.Entry) {
		for i := range all {
			all[i].after(e)
		}
	})
}

func (is *whatsLeft) after(e *history.Entry) {
	if !is.due || e.StartedAt.Before(is.since) {
		return
	}
	if left, due := leftBy(is.left, e); !due || len(left.Events) < len(is.left.Events) {
		is.left, is.due, is.by = left, due, append(is.by, e.Run)
	}
}

func (n *automation) stillDue(r waits.Run) (left waits.Run, due bool, err error) {
	is, err := whatsLeftOf([]waits.Run{r}, n.ranSince)
	return is[0].left, is[0].due, err
}

func (n *automation) itsDue(j dispatch.Job) (r waits.Run, due bool, err error) {
	if j.Kept == "" {
		return n.stillDue(waits.For(j.Why, time.Now()))
	}
	if r, due = n.waits.Get(j.Kept); !due {
		return r, false, nil
	}
	return n.stillDue(r)
}

func leftBy(r waits.Run, e *history.Entry) (left waits.Run, some bool) {
	if e.Origin != occurrence.OnEvent && e.Origin != occurrence.StoredClock {
		return r, true
	}
	if r.Time != nil || e.EventsNotKept > 0 && e.Occurrence == r.Key() {
		return r, e.Occurrence != r.Key()
	}
	left = r.Without(e.Events)
	return left, len(left.Events) > 0
}

func (n *automation) stillOwed(gap runstatus.Gap) (owed bool, err error) {
	c := n.gaps.CatchingUp()
	if c == nil || !slices.ContainsFunc(n.gaps.Taken(), func(g runstatus.Gap) bool { return g.Occurrence == gap.Occurrence }) {
		return false, nil
	}
	caughtUp := false
	err = n.ranSince(c.StartedAt, func(e *history.Entry) {
		caughtUp = caughtUp || occurrence.CatchesUp(e.Origin) && e.Occurrence == gap.Occurrence
	})
	return !caughtUp, err
}

func (n *automation) needsItsHistoryFrom(now time.Time) (since time.Time) {
	earliest := func(at time.Time) {
		if since.IsZero() || at.Before(since) {
			since = at
		}
	}
	if def := n.runnable(); def != nil && def.Config.gapWindow() != 0 {
		earliest(now.Add(-def.Config.gapWindow()))
	}
	for _, r := range n.waits.Runs() {
		earliest(r.Earliest())
	}
	if c := n.gaps.CatchingUp(); c != nil {
		earliest(c.StartedAt)
	}
	if on := n.place().Listening; on != nil {
		if e, ran, _ := n.history().runs.NewestSince(on.Since, isATimesRun); ran && e.For.After(on.Since) {
			earliest(e.StartedAt.Truncate(time.Second))
		}
	}
	return since
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }
