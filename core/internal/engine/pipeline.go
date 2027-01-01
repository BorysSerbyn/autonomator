package engine

import (
	"context"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	waits     context.Context
	sequencer *sequencer.Sequencer
	disp      *dispatch.Dispatcher
	runner    *streams.Runner
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, waits: outlasting(ctx, sequencer.WaitsAtMost), sequencer: a.graph.sequencer, disp: a.graph.disp}
	p.runner = &streams.Runner{Under: ctx, Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, Ended: p.ended, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.writer.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.sequencer.RunsUnder(ctx)
	p.disp.RunsUnder(ctx)
	return p
}

func outlasting(ctx context.Context, by time.Duration) context.Context {
	longer, end := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(by, end) })
	return longer
}

func (p *pipeline) heard(stream string, evs []occurrence.Observed) {
	p.a.graph.handsOn(p.waits, stream, evs, false)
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
