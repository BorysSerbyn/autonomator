package engine

import (
	"context"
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
	is.times = l.Owes(n.isAt())
	is.events, _ = n.withoutALine(append(n.waitForIt(), l.NothingCame(n.isAt())...))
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

const stillOwes = "still owes"

func stillOwedBy(n *automation) fromStateChange {
	return changeToIts(&appNode{}, n.Key()+" "+stillOwes)
}

func (n *appNode) saysWhoStillOwes(context.Context, *App, tryAgain) (ownChange[*appNode], error) {
	is := stillOwing{after: n.g.clock().read().at}
	for of := range all[*automation](n.g) {
		if of.catchesUp() || !of.owes().nothing() {
			is.by = append(is.by, stillOwedBy(of).part)
		}
	}
	switch {
	case len(is.by) == 0 && n.stillOwing.Load() == nil:
		return nil, nil
	case len(is.by) == 0:
		return func(n *appNode) error { n.stillOwing.Store(nil); return nil }, nil
	}
	return func(n *appNode) error {
		for _, piece := range is.by {
			n.g.writer.says(change{piece, whoeverNamesIt})
		}
		return n.stillOwing.holds(is)
	}, nil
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

func (n *automation) stillOwed(why occurrence.Actual) occurrence.Actual {
	if why.IsATime() {
		if at := why.At(); !n.latestTimeIn(at.Add(-time.Nanosecond), occurrence.Later(at, time.Now())).Before(at) {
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
	each := n.owes().events
	for _, ev := range due.Observed() {
		if i := slices.IndexFunc(each, ev.Is); i >= 0 {
			each[i] = ev
		}
	}
	return occurrence.Of(n.name, occurrence.OnEvent, each...)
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
	left, _ := n.withoutALine([]occurrence.Observed{ev})
	return len(left) == 0
}

func (n *automation) whatItsLinesLeave(due occurrence.Actual) (occurrence.Actual, error) {
	if due.IsATime() {
		return due, n.ranSince(due.At(), func(*history.Entry) {})
	}
	left, unread := n.withoutALine(due.Observed())
	return occurrence.Of(n.name, occurrence.OnEvent, left...), unread
}

func (n *automation) withoutALine(evs []occurrence.Observed) (left []occurrence.Observed, unread error) {
	since, mayHaveOne := time.Now(), false
	for _, ev := range evs {
		log := n.g.streamLog(ev.Stream)
		waits, logged := log.IsFor(ev.ID, n.name)
		waits = waits && !n.history().hasALineOf(ev)
		if waits || !logged {
			left = append(left, ev)
		}
		if waits && log.MayBeOver(ev.ID) || !logged {
			since, mayHaveOne = occurrence.Earlier(since, occurrence.Earlier(ev.At, ev.Heard)), true
		}
	}
	if mayHaveOne {
		unread = n.ranSince(since, func(e *history.Entry) { left = slices.DeleteFunc(left, e.IsFor) })
	}
	return left, unread
}

func (n *automation) stillWaitsFor(ev occurrence.Observed) bool {
	is, _ := n.g.streamLog(ev.Stream).IsFor(ev.ID, n.name)
	return is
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
