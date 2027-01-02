package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (n *automation) keepsSinceWhenItsOn(g *graph) {
	g.controls(n, sequencer.Controller, does("note since when automation "+n.name+" is on").shortly("note since when it's on"), n.notesSinceWhenItsOn,
		g.covers(n, changeToIts(n, "since when it may be on").shownAsOf(n), changeTo(n), changeToIts(n, stillOwes), changeToIts(&runHistory{name: n.name}, theRuns), changeToIts(&clockStream{}, itWentBack)))
	g.controller(n, does("note that automation "+n.name+" is on since now at the latest").shortly("note it's on since now at the latest"), n.isOnSinceNoLaterThanNow, changeToIts(&clockStream{}, itWentBack))
}

func (n *automation) notesSinceWhenItsOn(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*automation], error) {
	def, off := n.whileOn(), false
	if n.isYetToNoteItsOff() {
		_, off = n.whyOff(evaluating.Now(n.set))
	}
	if n.isToTakeAgain() || n.mayHaveTimesToLetGoOf() || !n.isToStartOver() && !off {
		return nil, nil
	}
	return func(w state.Write, n *automation) error {
		var is *occurrence.OnSince
		if def != nil {
			is = &occurrence.OnSince{ListensTo: def.listensTo(), Since: changedAt(by)}
		}
		n.onSince.Store(w, is)
		return nil
	}, nil
}

func changedAt(by sequencer.Fired) time.Time {
	at := time.Now()
	for _, c := range by.Because {
		if !c.Began.IsZero() {
			at = occurrence.Earlier(at, c.Began)
		}
	}
	return at
}

func (n *automation) isOnSinceNoLaterThanNow(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	is, now := n.onSince.Load(), n.g.clock().read().at
	if is == nil || !is.Since.After(now) {
		return nil, nil
	}
	return func(w state.Write, n *automation) error {
		n.onSince.Store(w, &occurrence.OnSince{ListensTo: is.ListensTo, Since: now})
		return nil
	}, nil
}

func (n *automation) isYetToNoteItsOff() bool { return n.onSince.Load() != nil && n.whileOn() == nil }

func (n *automation) isToStartOver() bool {
	is, def := n.onSince.Load(), n.whileOn()
	return def != nil && (is == nil || is.ListensTo != def.listensTo())
}

func (x *automationDefinition) listensTo() occurrence.ListensTo {
	to := occurrence.ListensTo{Schedule: x.Config.Schedule, Expect: x.Config.Expect.Schedule}
	if x.On != nil {
		to.Stream, to.Type = x.On.Stream, x.On.Type
	}
	return to
}

func (n *automation) letsGoOfItsTimes() bool {
	is := n.onSince.Load()
	return is != nil && is.Schedule != "" && (n.isYetToNoteItsOff() || n.isToStartOver())
}

func (n *automation) mayHaveTimesToLetGoOf() bool {
	return n.letsGoOfItsTimes() && (n.g.clock().read().lastTick().IsZero() || len(n.timesToLetGoOf()) > 0)
}

func (n *automation) timesToLetGoOf() []time.Time {
	if !n.letsGoOfItsTimes() {
		return nil
	}
	return slices.DeleteFunc(n.timesOwed(n.g.clock().read().lastTick()), func(at time.Time) bool {
		return slices.ContainsFunc(n.asksToRun(), func(why occurrence.Actual) bool { return why.IsATime() && why.At().Equal(at) })
	})
}

func (n *automation) timesOwed(upTo time.Time) []time.Time {
	is, most := n.onSince.Load(), 1
	if is == nil || is.Schedule == "" {
		return nil
	}
	if _, alone := n.standsAlone(); alone {
		most = runstatus.MaxGaps
	}
	times := is.Schedule.Newest(most, is.Since, upTo)
	if len(times) == 0 {
		return nil
	}
	ran, _ := n.history().latestTime(times[0].Add(-time.Nanosecond), upTo)
	return slices.DeleteFunc(times, func(at time.Time) bool { return !at.After(ran) })
}

func (g *graph) looksBackAtItsEventsFor() (long time.Duration) {
	for n := range all[*automation](g) {
		if def := n.runnable(); def != nil {
			long = max(long, def.Config.Expect.LooksBack())
		}
	}
	return long
}

func (n *automation) nothingCame(now time.Time) (missed occurrence.Observed, some bool) {
	def, is := n.runnable(), n.onSince.Load()
	if def == nil || def.On == nil || !def.Config.Expect.Set() || is == nil || now.IsZero() {
		return missed, false
	}
	e := def.Config.Expect
	since := occurrence.Later(is.Since, now.Add(-max(streams.SeenFor, e.LooksBack())))
	opened, closed := e.Closed(n.name, since, n.g.clock().read().back, now)
	if !closed || n.heardSince(opened) {
		return missed, false
	}
	missed = e.MissedEvent(def.On.Stream, opened)
	return missed, !n.isOver(missed)
}

func (n *automation) heardSince(opened time.Time) (heard bool) {
	on := n.runnable().On
	if n.g.streamLog(on.Stream).Came(opened, func(ev occurrence.Observed) bool {
		return ev.Reaches(n.name) && (ev.Type == "" || on.Matches(ev.Type))
	}) {
		return true
	}
	err := n.ranSince(opened, func(e *history.Entry) {
		came := func(ev occurrence.Observed) bool { return ev.Type != occurrence.Missed && !ev.At.Before(opened) }
		heard = heard || e.IsDue() && (len(e.EventsNamed) > 0 || slices.ContainsFunc(e.Events, came))
	})
	if err != nil {
		logf("%s: its runs since %s can't all be read, for whether anything came: %v", n.name, opened.Format(time.RFC3339), err)
	}
	return heard
}

func (n *automation) isOnSince() time.Time {
	if is := n.onSince.Load(); is != nil && !n.isToStartOver() {
		return is.Since
	}
	return time.Time{}
}

func (n *automation) wasOnAt(at time.Time) bool {
	since := n.isOnSince()
	if at.Nanosecond() == 0 {
		since = since.Truncate(time.Second)
	}
	return !at.Before(since)
}
