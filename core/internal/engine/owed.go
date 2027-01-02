package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type owed struct {
	times  []time.Time
	events []occurrence.Observed
}

func (is owed) nothing() bool { return len(is.times)+len(is.events) == 0 }

func (is owed) each(hook string, inBatches bool) (each []occurrence.Actual) {
	if len(is.times) > 0 {
		each = append(each, occurrence.At(hook, occurrence.OnEvent, is.times[len(is.times)-1]))
	}
	most := 1
	if inBatches {
		most = occurrence.MaxBatch
	}
	for evs := range slices.Chunk(is.events, most) {
		each = append(each, occurrence.Of(hook, occurrence.OnEvent, evs...))
	}
	return each
}

func (n *automation) owes() (is owed) {
	now := n.g.clock().read().lastTick()
	if !n.isToStartOver() {
		is.times = n.timesOwed(now)
	}
	is.events, _ = n.withoutALine(n.history().heldUp())
	if missed, some := n.nothingCame(now); some {
		is.events = append(is.events, missed)
	}
	for _, why := range n.asksToRun() {
		if why.IsATime() && !slices.ContainsFunc(is.times, why.At().Equal) {
			is.times = append(is.times, why.At())
		}
		for _, ev := range why.Observed() {
			if !slices.ContainsFunc(is.events, ev.Is) {
				is.events = append(is.events, ev)
			}
		}
	}
	slices.SortFunc(is.times, time.Time.Compare)
	slices.SortStableFunc(is.events, func(x, y occurrence.Observed) int { return x.Heard.Compare(y.Heard) })
	return is
}

func (n *appNode) saysWhoStillOwes(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	var owe []*automation
	for of := range all[*automation](n.g) {
		if of.stillOwesSome() {
			owe = append(owe, of)
		}
	}
	if len(owe) == 0 {
		return nil, nil
	}
	return func(w state.Write, n *appNode) error {
		for _, of := range owe {
			of.owedLast.Store(w, new(n.g.clock().read().at))
		}
		return nil
	}, nil
}

func (n *automation) stillOwesSome() bool {
	return n.catchesUp() || !n.owes().nothing() || n.isYetToNoteItsOff() || len(n.timesToLetGoOf()) > 0
}

func (n *automation) asksToRun() (whys []occurrence.Actual) {
	for _, why := range n.g.disp.Whys(n.name) {
		if why.Origin() != occurrence.OnEvent {
			continue
		}
		if why = n.stillOwed(why); !why.Empty() {
			whys = append(whys, why)
		}
	}
	return whys
}

func (n *automation) itsJobsAreFor() (evs []occurrence.Observed) {
	for _, why := range n.g.disp.Whys(n.name) {
		if why.Origin() == occurrence.OnEvent {
			evs = append(evs, why.Observed()...)
		}
	}
	return evs
}

func (n *automation) isMadeUpFor(due occurrence.Actual) bool {
	return due.IsATime() || slices.ContainsFunc(due.Observed(), func(ev occurrence.Observed) bool {
		return isThatNothingCame(ev) || slices.ContainsFunc(n.history().heldUp(), ev.Is)
	})
}

func (n *automation) stillOwed(why occurrence.Actual) occurrence.Actual {
	if why.IsATime() {
		if _, ran := n.history().latestTime(why.At().Add(-time.Nanosecond), why.At()); ran != "" {
			return occurrence.Actual{}
		}
		return why
	}
	left, _ := n.withoutALine(why.Observed())
	return occurrence.Of(n.name, occurrence.OnEvent, left...)
}

func (n *automation) withItsBatch(due occurrence.Actual) occurrence.Actual {
	if def := n.runnable(); def == nil || !def.Config.Batch || due.IsATime() {
		return due
	}
	return occurrence.Of(n.name, occurrence.OnEvent, n.owes().events...)
}

func (n *automation) timesUpTo(due occurrence.Actual) []time.Time {
	if !due.IsATime() {
		return nil
	}
	return append(n.timesOwed(due.At().Add(-time.Nanosecond)), due.At())
}

func (n *automation) isOver(ev occurrence.Observed) bool {
	left, _ := n.withoutALine([]occurrence.Observed{ev})
	return len(left) == 0
}

func (n *automation) whatItsLinesLeave(due occurrence.Actual) (occurrence.Actual, error) {
	if due.IsATime() {
		return due, n.ranSince(due.At(), func(*history.Entry) {})
	}
	left, unread := n.withoutALine(due.Observed())
	for _, ev := range left {
		_, cant := n.ranBeforeItsStreamWasRead(ev)
		unread = cmp.Or(unread, cant)
	}
	return occurrence.Of(n.name, occurrence.OnEvent, left...), unread
}

func (n *automation) ranBeforeItsStreamWasRead(ev occurrence.Observed) (ran bool, unread error) {
	if ev.At.Before(n.g.streamLog(ev.Stream).Since()) {
		unread = n.ranSince(ev.At, func(e *history.Entry) { ran = ran || e.IsFor(ev) })
	}
	return ran, unread
}

func (n *automation) withoutALine(evs []occurrence.Observed) (left []occurrence.Observed, unread error) {
	left = slices.DeleteFunc(slices.Clone(evs), n.history().hasALineOf)
	since, nothingCame := time.Now(), false
	for _, ev := range left {
		if isThatNothingCame(ev) {
			since, nothingCame = occurrence.Earlier(since, ev.At), true
		}
	}
	if nothingCame {
		unread = n.ranSince(since, func(e *history.Entry) { left = slices.DeleteFunc(left, e.IsFor) })
	}
	return left, unread
}

func isThatNothingCame(ev occurrence.Observed) bool { return ev.Type == occurrence.Missed }
