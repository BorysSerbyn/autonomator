package engine

import (
	"context"
	"errors"
	"io"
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
	woke   ownValue[time.Time]
	hour   theHour
	ticked shownValue[time.Time]
}

func (g *graph) clock() *clockStream { return known(g, &clockStream{}) }

func (g *graph) lastTick(withoutAClock time.Time) *time.Time {
	if n := g.clock(); n != nil {
		return n.ticked.Load()
	}
	return &withoutAClock
}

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

func readTime(_ context.Context, _ *App, j dispatch.Job) (ownChange[*clockStream], error) {
	now := time.Now()
	for _, ev := range j.Why.Observed() {
		now = ev.At
	}
	return func(n *clockStream) error {
		return errors.Join(n.ticked.holds(now), n.hour.holds(now.UTC().Format("2006-01-02T15")))
	}, nil
}

type theHour struct{ ownValue[string] }

func (*theHour) name() string { return "the hour" }

var aNewHour = fromStateChange{part: partOf((&clockStream{}).Key(), (&theHour{}).name()), of: (&clockStream{}).Key()}
