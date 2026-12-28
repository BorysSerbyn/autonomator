package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a      *App
	ctx    context.Context
	waits  context.Context
	disp   *dispatch.Dispatcher
	runner *streams.Runner
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, waits: outlasting(ctx, dispatch.WaitsAtMost), disp: a.graph.disp}
	p.runner = &streams.Runner{Under: ctx, Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Ended: p.ended, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: p.read}
	p.disp.RunsUnder(ctx)
	return p
}

func outlasting(ctx context.Context, by time.Duration) context.Context {
	longer, end := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(by, end) })
	return longer
}

func (p *pipeline) read(stream string, r streams.Read) {
	h := &handingOver{at: r.At}
	if len(r.Events) > 0 {
		h.to = p.a.graph.nowHearing(p.waits, stream)
	}
	if err := p.a.graph.writer.apply(&streamReading{Name: stream, Read: r, waitsFor: h.waitsFor(p.a.graph)}); err != nil {
		logf("stream %s: %v", stream, err)
	}
	p.disp.Take(h.jobs...)
}

func (p *pipeline) ended(stream string) {
	if err := p.a.graph.writer.apply(&streamEnded{stream}); err != nil {
		logf("stream %s: %v", stream, err)
	}
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Close()
}
