package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (n *automation) keepsSinceWhenItsOn() {
	looper.Controller(n, looper.Does("note since when automation "+n.name+" is on").Shortly("note since when it's on"), n.notesSinceWhenItsOn,
		looper.Covers(n, looper.ChangeToIts(n, "since when it may be on").ShownAsOf(n), looper.ChangeTo(n), looper.ChangeToIts(n, stillOwes), looper.ChangeToIts(&runHistory{name: n.name}, theRuns), looper.ChangeToIts(&clockStream{}, itWentBack)))
	looper.Controller(n, looper.Does("note that automation "+n.name+" is on since now at the latest").Shortly("note it's on since now at the latest"), n.followsTheClockBack, looper.ChangeToIts(&clockStream{}, itWentBack))
}

func (n *automation) notesSinceWhenItsOn(on looper.Turn) (looper.Change[*automation], error) {
	def, was := n.runnable(), n.onSince.Load()
	off, _ := n.whyOff(evaluating.Now(n.set))
	of, why := n.letsGoOf()
	hasYetToLetGo := n.lastNotedOnASchedule() != nil && (n.g.clock().read().lastTick().IsZero() || len(of.times) > 0)
	if why == "" || n.isToTakeAgain() || hasYetToLetGo || off != "" && was == nil {
		return nil, nil
	}
	return func(w looper.Write, n *automation) error {
		var is *occurrence.OnSince
		if off == "" && def != nil {
			is = &occurrence.OnSince{ListensTo: def.listensTo(), Since: on.Began()}
		}
		n.onSince.Store(w, is)
		return nil
	}, nil
}

func (n *automation) letsGoOf() (of owed, why string) {
	switch off, stays := n.whyOff(evaluating.Now(n.set)); {
	case off != "" && stays:
		return n.owes(), off
	case off == "" && n.isToStartOver():
		return owed{times: n.timesNoJobIsFor()}, "its schedule was edited"
	}
	return of, ""
}

func (n *automation) followsTheClockBack(looper.Turn) (looper.Change[*automation], error) {
	is, now := n.onSince.Load(), n.g.clock().read().at
	if is == nil || !is.Since.After(now) {
		return nil, nil
	}
	return func(w looper.Write, n *automation) error {
		n.onSince.Store(w, &occurrence.OnSince{ListensTo: is.ListensTo, Since: now})
		return nil
	}, nil
}

func (n *automation) isToStartOver() bool {
	is, def := n.onSince.Load(), n.runnable()
	return n.enabled() && def != nil && (is == nil || is.ListensTo != def.listensTo())
}

func (x *automationDefinition) listensTo() occurrence.ListensTo {
	to := occurrence.ListensTo{Schedule: x.Config.Schedule, Expect: x.Config.Expect.Schedule}
	if x.On != nil {
		to.Stream, to.Type = x.On.Stream, x.On.Type
	}
	return to
}

func (n *automation) timesNoJobIsFor() []time.Time {
	return slices.DeleteFunc(n.timesOwed(n.g.clock().read().lastTick()), n.hasAJobFor)
}

func (n *automation) hasAJobFor(at time.Time) bool {
	return slices.ContainsFunc(n.asksToRun(), func(why occurrence.Actual) bool { return why.IsATime() && why.At().Equal(at) })
}

func (n *automation) lastNotedOnASchedule() *occurrence.OnSince {
	if is := n.onSince.Load(); is != nil && is.Schedule != "" {
		return is
	}
	return nil
}

func (n *automation) timesOwed(upTo time.Time) []time.Time {
	is, most := n.lastNotedOnASchedule(), 1
	if is == nil {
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

func (n *automation) sinceWhenOn() time.Time {
	if is := n.onSince.Load(); is != nil && !n.isToStartOver() {
		return is.Since
	}
	return time.Time{}
}

func (n *automation) wasOnAt(at time.Time) bool {
	since := n.sinceWhenOn()
	if at.Nanosecond() == 0 {
		since = since.Truncate(time.Second)
	}
	return !at.Before(since)
}
