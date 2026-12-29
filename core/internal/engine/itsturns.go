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

type turn struct {
	history.Entry
	with *automationDefinition
}

func (n *automation) history() *runHistory {
	if is := known(n.g, &runHistory{name: n.name}); is != nil {
		return is
	}
	return &runHistory{name: n.name, tending: tending{g: n.g}, runs: archive.InMemory(archive.Keep[history.Entry]{})}
}

func (n *automation) itsTurns() []*turn { return n.turns.Load().each() }

func (n *automation) hasTurn(is func(t *turn) bool) bool {
	return slices.ContainsFunc(n.itsTurns(), is)
}

func (n *automation) runsNow() (now []history.Entry) {
	for _, t := range n.itsTurns() {
		now = append(now, t.Entry)
	}
	return now
}

func (g *graph) runsNow() (now []history.Entry) {
	for _, n := range all[*automation](g) {
		now = append(now, n.runsNow()...)
	}
	return now
}

func (n *automation) openTurn(run runstatus.Run) *turn {
	for _, t := range n.itsTurns() {
		waited := run.QueuedAt != nil && t.QueuedAt != nil && t.QueuedAt.Equal(*run.QueuedAt)
		if !t.Ended() && (waited || run.OccurrenceID != "" && t.OccurrenceID == run.OccurrenceID) {
			return t
		}
	}
	return nil
}

func (n *automation) notes(e history.Entry, with *automationDefinition) history.Entry {
	e.Hook = n.name
	now := slices.Clone(n.itsTurns())
	i := slices.IndexFunc(now, func(t *turn) bool { return t.ID == e.ID })
	if was := n.openTurn(e.Run); e.ID == "" && was != nil {
		i = slices.Index(now, was)
	}
	if i >= 0 {
		e.ID = now[i].ID
		id, _ := e.Filed()
		e = e.FiledAs(id)
		now[i] = &turn{e, cmp.Or(with, now[i].with)}
	} else {
		e = n.history().runs.Named(e, func(id string) bool {
			return n.hasTurn(func(t *turn) bool { return t.ID == n.name+"/"+id })
		})
		now = append(now, &turn{e, with})
	}
	n.turns.Store(new(pointers[*turn](now)))
	return e
}

func (n *automation) forgetsItWaits(j dispatch.Job) {
	waits := n.openTurn(runstatus.Run{QueuedAt: j.QueuedAt, OccurrenceID: j.Why.ID()})
	n.forgetsTurns(func(t *turn) bool { return t == waits })
}

func (n *automation) forgetsTurns(these func(t *turn) bool) {
	n.turns.Store(new(pointers[*turn](slices.DeleteFunc(slices.Clone(n.itsTurns()), these))))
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
	return evaluating.Of2(&n.turns, alongLines(&n.lines, (*runHistory).runsRead), latestOf)
}

func latestOf(turns *pointers[*turn], recorded []runsRead) (is runsRead) {
	for _, r := range recorded {
		is = r
	}
	for _, t := range turns.each() {
		if isALastRun(t.Entry) && (is.last == nil || t.ID == is.last.ID || !t.StartedAt.Before(is.last.StartedAt)) {
			is.last = &t.Run
		}
		if t.Result != nil && !t.StartedAt.Before(is.priced.StartedAt) {
			is.priced = t.Entry
		}
	}
	return is
}

func (n *automation) lastRun() *runstatus.Run {
	return latestOf(n.turns.Load(), []runsRead{n.history().read()}).last
}

func (n *automation) ranSince(at time.Time) (ran []history.Entry, err error) {
	for _, t := range n.itsTurns() {
		if t.Began() && !t.StartedAt.Before(at) {
			ran = append(ran, t.Entry)
		}
	}
	recorded, err := n.history().runs.Since(at)
	return append(ran, recorded...), err
}

func (n *automation) stillDue(r waits.Run) (left waits.Run, due bool, err error) {
	ran, err := n.ranSince(r.Earliest())
	for _, e := range ran {
		r, due = leftBy(r, e)
		if !due {
			return r, false, err
		}
	}
	return r, true, err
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

func leftBy(r waits.Run, e history.Entry) (left waits.Run, some bool) {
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
	ran, err := n.ranSince(c.StartedAt)
	return !slices.ContainsFunc(ran, func(e history.Entry) bool {
		return occurrence.CatchesUp(e.Origin) && e.Occurrence == gap.Occurrence
	}), err
}

func (n *automation) stillReads(now time.Time) (since time.Time, resumesFrom string) {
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
			resumesFrom = e.ID
		}
	}
	return since, resumesFrom
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }
