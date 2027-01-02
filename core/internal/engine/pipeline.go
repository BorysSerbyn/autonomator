package engine

import (
	"context"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	sequencer *sequencer.Sequencer
	disp      *dispatch.Dispatcher
	runner    *streams.Runner
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, sequencer: a.graph.sequencer, disp: a.graph.disp}
	writes := func(stream string, c Mutation) {
		if err := a.graph.writer.apply(c); err != nil {
			logf("stream %s: %v", stream, err)
		}
	}
	p.runner = &streams.Runner{Under: ctx, UntilAwake: sysenv.UntilFullyAwake, MinBackoff: time.Second, Log: logf, ReadsFrom: a.graph.readsFrom,
		Change: func(stream string, r streams.Read) {
			if a.graph.onceWhoHearsItIsKnown(ctx, stream) == nil {
				writes(stream, &streamReading{stream, r})
			}
		}, Ended: func(stream string) { writes(stream, &streamEnded{stream}) }}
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
