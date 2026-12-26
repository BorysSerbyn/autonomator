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

type theHour struct {
	leafOfTheApp
	tending
	is atomic.Pointer[string]
}

func (*theHour) Name() string                { return "the hour" }
func (n *theHour) Key() string               { return n.Name() }
func (*theHour) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func (n *theHour) joined(g *graph) {
	n.tending.joined(g)
	n.is.Store(new(hourNow()))
}

func hourNow() string { return time.Now().UTC().Format("2006-01-02T15") }

func readHour(context.Context, *App, dispatch.Due) (ownChange[*theHour], error) {
	hour := hourNow()
	return func(n *theHour) (bool, error) { return holds(&n.is, hour), nil }, nil
}

func aNewHour() fromState { return changeTo(&theHour{}) }
