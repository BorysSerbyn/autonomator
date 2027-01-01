package engine

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type clockStream struct {
	leafOfTheApp
	tending
	woke   value[time.Time]
	hour   theHour
	ticked namedValue[timeRead]
}

type timeRead struct{ at, hadItsTurn, back time.Time }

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
	n.ticked.Store(&timeRead{at: time.Now()})
}

func (n *clockStream) read() timeRead {
	if n == nil {
		return timeRead{at: time.Now()}
	}
	return *n.ticked.Load()
}

func (*clockStream) Name() string  { return theClock }
func (n *clockStream) Key() string { return streamKey + n.Name() }
func ticks(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	var since time.Time
	return sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		t := occurrence.Tick{Since: since, At: at}
		since = at
		return events.Emit(occurrence.Ticked, t.Data())
	})
}

func whatItsTimeFor(since, at time.Time) (each []string) {
	for _, p := range []time.Duration{occurrence.TickEvery, time.Minute, 5 * time.Minute, time.Hour} {
		if at.Truncate(p).After(since) {
			each = append(each, p.String())
		}
	}
	return each
}

func timesUp(ctx context.Context, _ string, w io.Writer) error {
	events, since := streams.NewEmitter(w), time.Now()
	return sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		for _, each := range whatItsTimeFor(since, at) {
			if err := events.Emit(each, nil); err != nil {
				return err
			}
		}
		since = at
		return nil
	})
}

func seconds(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	return sysenv.Every(ctx, time.Second, func(time.Time) error { return events.Emit(everySecond.Event, nil) })
}

func readTime(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*clockStream], error) {
	return func(n *clockStream) error {
		is := n.read()
		is.at = time.Now()
		for _, ev := range by.Observed {
			if t, ticked := occurrence.TickOf(ev); ticked {
				is = is.after(t)
			}
		}
		return errors.Join(n.ticked.holds(is), n.hour.holds(is.at.UTC().Format("2006-01-02T15")))
	}, nil
}

type theHour struct{ namedValue[string] }

func (*theHour) name() string { return "the hour" }

var aNewHour = changeToIts(&clockStream{}, (&theHour{}).name())

const theTick = "ticked"

var theLastTick = partOf((&clockStream{}).Key(), theTick)

func (g *graph) theTime() evaluating.Input[time.Time] {
	return evaluating.State(theLastTick, func() time.Time { return g.clock().read().at })
}

func (n *appNode) saysWhatDayItIs(g *graph) {
	n.today = g.evaluator(n, WhatDayItIs, evaluating.Of1(g.theTime(), func(now time.Time) time.Time {
		y, m, d := now.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}))
}
