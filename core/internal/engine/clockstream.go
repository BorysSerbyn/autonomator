package engine

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type clockStream struct {
	leafOfTheApp
	tending
	woke   ownValue[time.Time]
	hour   theHour
	ticked namedValue[time.Time]
}

func (g *graph) clock() *clockStream { return known(g, &clockStream{}) }

func (n *clockStream) joined(g *graph) {
	n.tending.joined(g)
	n.ticked.Store(new(time.Now()))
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

func readTime(_ context.Context, _ *App, j dispatch.Job) (ownChange[*clockStream], error) {
	now := time.Now()
	for _, ev := range j.Why.Observed() {
		now = ev.At
	}
	return func(n *clockStream) error {
		return errors.Join(n.ticked.holds(now), n.hour.holds(now.UTC().Format("2006-01-02T15")))
	}, nil
}

type theHour struct{ namedValue[string] }

func (*theHour) name() string { return "the hour" }

var aNewHour = changeToIts(&clockStream{}, (&theHour{}).name())

const theTick = "ticked"

var theLastTick = partOf((&clockStream{}).Key(), theTick)

func (g *graph) theTime() evaluating.Input[time.Time] {
	return evaluating.State(theLastTick, func() time.Time {
		if n := g.clock(); n != nil {
			return *n.ticked.Load()
		}
		return time.Now()
	})
}

func (n *appNode) saysWhatDayItIs(g *graph) {
	n.today = g.evaluator(n, WhatDayItIs, evaluating.Of1(g.theTime(), func(now time.Time) time.Time {
		y, m, d := now.Local().Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}))
}
