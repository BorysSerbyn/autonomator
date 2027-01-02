package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type clockStream struct {
	leafOfTheApp
	tending
	woke   state.Value[time.Time]
	hour   theHour
	ticked state.NamedValue[timeRead]
}

type timeRead struct{ at, hadItsTurn, back time.Time }

func (is timeRead) lastTick() time.Time {
	if is.back.IsZero() {
		return is.back
	}
	return is.at
}

const itWentBack = "it went back"

func (is timeRead) after(t occurrence.Tick) timeRead {
	is.at, is.hadItsTurn = t.At, t.Since
	if t.ComesBack() {
		is.hadItsTurn, is.back = t.At, t.At
	}
	return is
}

func (g *graph) clock() *clockStream { return known(g, &clockStream{}) }

func (n *clockStream) joined(g *graph) {
	n.tending.joined(g)
	n.ticked.Starts(&timeRead{at: time.Now()})
}

func (n *clockStream) read() timeRead {
	if n == nil {
		return timeRead{at: time.Now()}
	}
	return *n.ticked.Load()
}

func (*clockStream) Name() string  { return theClock }
func (n *clockStream) Key() string { return streamKey + n.Name() }

const clockTicks outside.Stream[occurrence.Tick] = theClock

func ticks(ctx context.Context, tell func(occurrence.Tick)) error {
	var since time.Time
	return sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		tell(occurrence.Tick{Since: since, At: at})
		since = at
		return nil
	})
}

func whatItsTimeFor(beats []time.Duration, since, at time.Time) []time.Duration {
	return slices.DeleteFunc(slices.Clone(beats), func(beat time.Duration) bool { return !at.Truncate(beat).After(since) })
}

func timesUp(beats ...time.Duration) outside.Bringing[time.Duration] {
	return func(ctx context.Context, tell func(time.Duration)) error {
		since := time.Now()
		return sysenv.Every(ctx, beats[0], func(at time.Time) error {
			for _, each := range whatItsTimeFor(beats, since, at) {
				tell(each)
			}
			since = at
			return nil
		})
	}
}

func readTime(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*clockStream], error) {
	return func(w state.Write, n *clockStream) error {
		was := n.read()
		is := was
		is.at = time.Now()
		for _, t := range clockTicks.In(by) {
			is = is.after(t)
		}
		if was.back.IsZero() || is.at.Before(was.at) {
			n.g.state.Moved(state.PartOf(n.Key(), itWentBack))
		}
		return errors.Join(n.ticked.Holds(w, is), n.hour.Holds(w, is.at.UTC().Format("2006-01-02T15")))
	}, nil
}

type theHour struct{ state.NamedValue[string] }

func (*theHour) Called() string { return "the hour" }

var aNewHour = changeToIts(&clockStream{}, (&theHour{}).Called())

const theTick = "ticked"

var theLastTick = state.PartOf((&clockStream{}).Key(), theTick)

func (g *graph) theTime() evaluating.Input[time.Time] {
	return evaluating.State(theLastTick, func() time.Time { return g.clock().read().at })
}

func (n *appNode) saysWhatDayItIs(g *graph) {
	n.today = g.evaluator(n, WhatDayItIs, evaluating.Of1(g.theTime(), func(now time.Time) time.Time {
		y, m, d := now.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}))
}
