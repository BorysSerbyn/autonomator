package engine

import (
	"context"
	"io"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type clockStream struct {
	leafOfTheApp
	elements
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
