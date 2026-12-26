package engine

import (
	"context"
	"io"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type clockStream struct {
	leafOfTheApp
	tending
	woke atomic.Pointer[time.Time]
}

func (g *graph) clock() *clockStream { return known(g, &clockStream{}) }

func (*clockStream) Name() string                { return theClock }
func (n *clockStream) Key() string               { return streamKey + n.Name() }
func (*clockStream) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func ticks(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	var since time.Time
	return sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		t := occurrence.Tick{Since: since, At: at}
		since = at
		return events.Emit(occurrence.Ticked, t.Data())
	})
}

type today struct {
	leafOfTheApp
	tending
	date atomic.Pointer[string]
}

func (*today) Name() string                { return "today" }
func (n *today) Key() string               { return n.Name() }
func (*today) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func (n *today) joined(g *graph) {
	n.tending.joined(g)
	n.date.Store(new(dateNow()))
}

func dateNow() string { return time.Now().Format(time.DateOnly) }

func readDate(context.Context, *App, dispatch.Due) (ownChange[*today], error) {
	date := dateNow()
	return func(n *today) (bool, error) { return holds(&n.date, date), nil }, nil
}

func aNewDay() fromState { return changeTo(&today{}) }
