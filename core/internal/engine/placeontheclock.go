package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const itsPlace = "place"

func (n *automation) keepsItsPlace(g *graph) {
	onTheClock := g.evaluator(n, "whether it's on the clock", evaluating.Of2(&n.definition, &n.place, isOnTheClock))
	g.sensor(n, does("keep the place of automation "+n.name+" on the clock").shortly("keep its place on the clock"), n.hearsTheClock, onStream(theClock).onlyWhile(onTheClock))
	g.controller(n, does("keep the place of automation "+n.name+" as it's turned off or edited").shortly("keep its place as it's turned off or edited"), n.placeAsItChanges, changeTo(n).onlyWhile(onTheClock))
}

func isOnTheClock(def *automationDefinition, place *occurrence.Place) bool {
	return def.runs() && (def.Config.Schedule != "" || def.Config.Expect.Set()) || place != nil && place.Kept() != nil
}

func (n *automation) hearsTheClock(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*automation], error) {
	var ticks []occurrence.Tick
	for _, ev := range by.Observed {
		if t, ticked := occurrence.TickOf(ev); ticked {
			ticks = append(ticks, t)
		}
	}
	return n.movesOn(func(occurrence.Place) []occurrence.Tick { return ticks }), nil
}

func (n *automation) placeAsItChanges(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if !n.isAt().Hears {
		return nil, nil
	}
	return n.movesOn(func(is occurrence.Place) []occurrence.Tick {
		heardUpTo := occurrence.Later(n.g.clock().read().at, is.UpTo)
		return []occurrence.Tick{{Since: heardUpTo, At: heardUpTo}}
	}), nil
}

func (n *automation) movesOn(by func(is occurrence.Place) []occurrence.Tick) ownChange[*automation] {
	next := func() occurrence.Place {
		is := n.isAt()
		for _, t := range by(is) {
			is = n.listener().MovesOn(t, is)
		}
		return is
	}
	if evaluating.Same(next(), n.isAt()) {
		return nil
	}
	return func(n *automation) error { n.isNowAt(new(next())); return nil }
}

func (n *automation) listener() occurrence.Listener {
	l := occurrence.Listener{Name: n.name, Back: n.g.clock().read().back, Listens: n.listens, Ran: n.latestTimeSince, Heard: n.heardSince, Owed: func(missed occurrence.Observed) bool { return !n.isOver(missed) }}
	if def := n.runnable(); def != nil {
		if l.Trigger = def.Config.Trigger; def.On != nil {
			l.Stream = def.On.Stream
		}
		if def.Config.StandsAlone {
			l.Keeps = runstatus.MaxGaps
		}
	} else if rec := n.trusted.Load(); rec != nil && rec.Trigger != nil {
		l.Stream = rec.Trigger.Stream
		if rec.Trigger.Expect != nil {
			l.Trigger.Expect, _ = rec.Trigger.Expect.Expectation("expect")
		}
	}
	return l
}

func (n *automation) latestTimeSince(since time.Time) time.Time {
	return n.latestTimeIn(since, time.Now())
}

func (n *automation) latestTimeIn(since, upTo time.Time) time.Time {
	last, _, err := n.history().newestTime(since, upTo)
	if err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, since.Format(time.RFC3339), err)
	}
	return last
}

func (n *automation) heardSince(opened time.Time) (heard bool) {
	if def := n.runnable(); def != nil && def.On != nil {
		heard = n.g.streamLog(def.On.Stream).Came(opened, func(ev occurrence.Observed) bool {
			return ev.Reaches(n.name) && (ev.Type == "" || def.On.Matches(ev.Type))
		})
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
