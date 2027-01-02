package engine

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	for _, why := range n.asksToRun() {
		if why.IsATime() && !slices.ContainsFunc(is.times, why.At().Equal) {
			is.times = append(is.times, why.At())
		}
		is.events = append(is.events, why.Observed()...)
	}
	slices.SortFunc(is.times, time.Time.Compare)
	slices.SortStableFunc(is.events, func(x, y occurrence.Observed) int { return x.Heard.Compare(y.Heard) })
	return is
}

func (n *appNode) saysWhoStillOwes(looper.Turn) (looper.Change[*appNode], error) {
	var owe []*automation
	for of := range all[*automation](n.g) {
		if of.stillOwesSome() {
			owe = append(owe, of)
		}
	}
	if len(owe) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *appNode) error {
		for _, of := range owe {
			of.owedLast.Store(w, new(n.g.clock().read().at))
		}
		return nil
	}, nil
}

func (n *automation) stillOwesSome() bool {
	off, _ := n.whyOff(evaluating.Now(n.set))
	return n.catchesUp() || !n.owes().nothing() || n.onSince.Load() != nil && (off != "" || n.isToStartOver())
}

func (n *automation) asksToRun() (whys []occurrence.Actual) {
	for _, j := range n.jobs() {
		if j.Why.Origin() != occurrence.OnEvent {
			continue
		}
		if why := n.stillOwed(j.Why); !why.Empty() {
			whys = append(whys, why)
		}
	}
	return whys
}

func (n *automation) eventsAskedFor() (evs []occurrence.Observed) {
	for _, why := range n.asksToRun() {
		evs = append(evs, why.Observed()...)
	}
	return evs
}

func (n *automation) itsJobsAreFor() (evs []occurrence.Observed) {
	for _, j := range n.jobs() {
		if j.Why.Origin() == occurrence.OnEvent {
			evs = append(evs, j.Why.Observed()...)
		}
	}
	return evs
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
		_, cant := n.ranBeforeWhatItsLogRemembers(ev)
		unread = cmp.Or(unread, cant)
	}
	return occurrence.Of(n.name, occurrence.OnEvent, left...), unread
}

func (n *automation) ranBeforeWhatItsLogRemembers(ev occurrence.Observed) (ran bool, unread error) {
	if ev.At.Before(occurrence.Later(n.g.streamLog(ev.Stream).Since(), time.Now().Add(-streams.SeenFor))) {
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
