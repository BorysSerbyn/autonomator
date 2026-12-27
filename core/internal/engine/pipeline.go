package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a        *App
	ctx      context.Context
	waits    context.Context
	disp     *dispatch.Dispatcher
	runner   *streams.Runner
	welcomed map[*subscribedTo]*subscribers
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, waits: outlasting(ctx, dispatch.WaitsAtMost), disp: a.graph.disp, welcomed: map[*subscribedTo]*subscribers{}}
	p.runner = &streams.Runner{Under: ctx, Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, Ended: p.ended, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.writer.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp.RunsUnder(ctx)
	return p
}

func outlasting(ctx context.Context, by time.Duration) context.Context {
	longer, end := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(by, end) })
	return longer
}

func (p *pipeline) heard(stream string, evs []occurrence.Observed) {
	p.a.graph.heard(p.waits, stream, evs...)
}

func (p *pipeline) ended(stream string) {
	if err := p.a.graph.writer.apply(&streamEnded{stream}); err != nil {
		logf("stream %s: %v", stream, err)
	}
}

func (p *pipeline) begin() (settled func(ctx context.Context) error) {
	g := p.a.graph
	app := g.theApp()
	keeps := app.told.keeper.on()
	_ = g.writer.apply(&changeOf[*appNode]{app, func(n *appNode) error {
		n.told.list.Store(&subscribers{of: map[string][]trigger{}, to: map[string][]trigger{anyPart: keeps}})
		return nil
	}})
	g.writer.onceWritten(p.heardChanges)
	return g.disp.Awaiting(append(given(keeps, changed(justSubscribed)), statusChanged())...)
}

func (p *pipeline) heardChanges(said []change) (heeded func(ctx context.Context) error) {
	g := p.a.graph
	state := g.subscribedTo(string(stateChanges))
	jobs := given(p.newOn(state), changed(justSubscribed))
	if latest := g.judged; latest != nil {
		jobs = append(jobs, given(p.newOn(g.subscribedTo(string(theStatus))), latest.lastTaken(time.Now()))...)
	}
	shown := false
	for _, c := range said {
		shown = shown || c.to != itsOwn
		if c.to == theStatusOnly {
			continue
		}
		on := state.hearing(c.part)
		if c.to == anyone {
			on = slices.Concat(on, state.hearing(anyPart))
		}
		jobs = append(jobs, given(on, changed(c.part))...)
	}
	if shown {
		jobs = append(jobs, statusChanged())
	}
	ended := p.disp.Awaiting(jobs...)
	return func(ctx context.Context) error {
		if err := ended(ctx); ctx.Err() != nil {
			return err
		}
		return nil
	}
}

func (p *pipeline) newOn(to *subscribedTo) (added []trigger) {
	is, was := to.list.Load(), p.welcomed[to]
	if is != was {
		p.welcomed[to] = is
		added = is.without(was)
	}
	return added
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Close()
}
