package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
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
	l := n.listener()
	is.times, is.events = l.Owes(n.isAt()), n.withoutALine(append(n.waitForIt(), l.NothingCame(n.isAt())...))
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

func (n *automation) owesSomething() bool { return !n.owes().nothing() }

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

func (n *automation) stillOwed(why occurrence.Actual) occurrence.Actual {
	if why.IsATime() {
		if at := why.At(); !n.latestTimeIn(at.Add(-time.Nanosecond), occurrence.Later(at, time.Now())).Before(at) {
			return occurrence.Actual{}
		}
		return why
	}
	return occurrence.Of(n.name, occurrence.OnEvent, slices.DeleteFunc(n.withoutALine(why.Observed()), n.isOver)...)
}

func (n *automation) withItsBatch(due occurrence.Actual) occurrence.Actual {
	if def := n.runnable(); def == nil || !def.Config.Batch || due.IsATime() {
		return due
	}
	each := n.owes().events
	for _, ev := range due.Observed() {
		if i := slices.IndexFunc(each, ev.Is); i >= 0 {
			each[i] = ev
		}
	}
	return occurrence.Of(n.name, occurrence.OnEvent, each...)
}

func (n *automation) whole(due occurrence.Actual) (whole occurrence.Actual, unread []*turnedAway) {
	if due.IsATime() {
		return due, nil
	}
	evs := due.Observed()
	each := evs[:0]
	for _, ev := range evs {
		if ev.Data == nil {
			var err error
			if ev, err = n.g.streamLog(ev.Stream).Whole(ev); err != nil {
				unread = append(unread, notRun(occurrence.Of(n.name, occurrence.OnEvent, ev), droppedRun(nil, "not run: its event can't be read: "+innermost(err))))
				continue
			}
		}
		each = append(each, ev)
	}
	return occurrence.Of(n.name, occurrence.OnEvent, each...), unread
}

func (n *automation) timesUpTo(due occurrence.Actual) []time.Time {
	at := n.isAt()
	if !due.IsATime() || at.Listening == nil {
		return nil
	}
	before := due.At().Add(-time.Nanosecond)
	if at.Listening.Until != nil {
		before = occurrence.Earlier(before, at.UpTo)
	}
	at.UpTo = before
	return append(n.listener().Owes(at), due.At())
}

func (n *automation) isOver(ev occurrence.Observed) bool {
	waits, logged := n.g.streamLog(ev.Stream).IsFor(ev.ID, n.name)
	if logged {
		return !waits
	}
	had := false
	_ = n.ranSince(occurrence.Earlier(ev.At, ev.Heard), func(e *history.Entry) { had = had || e.IsFor(ev) })
	return had
}

func (n *automation) withoutALine(evs []occurrence.Observed) []occurrence.Observed {
	left, _ := withoutLines(evs, func(since time.Time, each func(*history.Entry)) error {
		n.history().runs.KeptSince(since, each)
		return nil
	})
	return left
}

func (n *automation) whatItsLinesLeave(due occurrence.Actual) (occurrence.Actual, error) {
	if due.IsATime() {
		return due, n.ranSince(due.At(), func(*history.Entry) {})
	}
	left, unread := withoutLines(due.Observed(), n.ranSince)
	return occurrence.Of(n.name, occurrence.OnEvent, left...), unread
}

func withoutLines(evs []occurrence.Observed, ranSince func(time.Time, func(*history.Entry)) error) ([]occurrence.Observed, error) {
	if len(evs) == 0 {
		return evs, nil
	}
	since := time.Now()
	for _, ev := range evs {
		since = occurrence.Earlier(since, occurrence.Earlier(ev.At, ev.Heard))
	}
	err := ranSince(since, func(e *history.Entry) { evs = slices.DeleteFunc(evs, e.IsFor) })
	return evs, err
}

func (n *automation) waitForIt() (evs []occurrence.Observed) {
	n.g.eachLog(func(_ string, log streams.Log) {
		log.EachWaiting(func(ev occurrence.Observed, whoFor []string) {
			if slices.Contains(whoFor, n.name) {
				evs = append(evs, ev)
			}
		})
	})
	return evs
}
