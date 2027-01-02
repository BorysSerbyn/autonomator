package engine

import (
	"context"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	sequencer *sequencer.Sequencer
	disp      *dispatch.Dispatcher
	runner    *outside.Runner
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, sequencer: a.graph.sequencer, disp: a.graph.disp}
	onceItsHeard := func(stream string, tells func()) {
		if a.graph.onceWhoHearsItIsKnown(ctx, stream) == nil {
			tells()
		}
	}
	p.runner = &outside.Runner{Under: ctx, UntilAwake: sysenv.UntilFullyAwake, MinBackoff: time.Second, Log: logf,
		Tells: func(ev sequencer.Event) { onceItsHeard(ev.Stream, func() { a.graph.isTold(ev) }) },
		Went: func(stream string, how outside.Went) {
			onceItsHeard(stream, func() { a.graph.streamWent(stream, how) })
		},
		Ended: func(stream string) { a.graph.writes(stream, &streamEnded{stream}) }}
	p.sequencer.RunsUnder(ctx)
	p.disp.RunsUnder(ctx)
	return p
}

func (p *pipeline) stop() {
	var stopped sync.WaitGroup
	stopped.Go(p.runner.Stop)
	stopped.Go(p.sequencer.Close)
	stopped.Wait()
}
