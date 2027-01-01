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
	p.runner = &streams.Runner{Under: ctx, Awake: sysenv.FullyAwake, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, StreamLog: a.graph.streamLog, Change: p.came, Ended: p.ended}
	p.sequencer.RunsUnder(ctx)
	p.disp.RunsUnder(ctx)
	return p
}

func (p *pipeline) came(stream string, r streams.Read) {
	if err := p.a.graph.writer.apply(&streamReading{stream, r}); err != nil {
		logf("stream %s: %v", stream, err)
	}
}

func (p *pipeline) ended(stream string) {
	if err := p.a.graph.writer.apply(&streamEnded{stream}); err != nil {
		logf("stream %s: %v", stream, err)
	}
}

func (p *pipeline) stop() {
	var stopped sync.WaitGroup
	stopped.Go(p.runner.Stop)
	stopped.Go(p.sequencer.Close)
	stopped.Wait()
}
