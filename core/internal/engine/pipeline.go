package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a        *App
	ctx      context.Context
	disp     *dispatch.Dispatcher
	runner   *streams.Runner
	welcomed map[*subscribedTo]*subscribers
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, disp: a.graph.disp, welcomed: map[*subscribedTo]*subscribers{}}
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

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed) {
	p.a.graph.heard(ctx, stream, evs...)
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
	var list triggered
	for _, t := range keeps {
		t.hear(stateChanged{[]string{justSubscribed}, time.Now()}, &list)
	}
	return g.disp.Awaiting(append(list.jobs(), statusChanged())...)
}

func (p *pipeline) heardChanges(said []change) (heeded func(ctx context.Context) error) {
	var list triggered
	state, now := p.a.graph.subscribedTo(stateChanges), time.Now()
	p.welcomes(state, stateChanged{[]string{justSubscribed}, now}, &list)
	if latest := p.a.graph.judged; latest != nil {
		p.welcomes(p.a.graph.subscribedTo(string(theStatus)), snapshotTaken(latest.lastTaken(now)), &list)
	}
	shown := false
	for _, c := range said {
		shown = shown || c.to != itsOwn
		if c.to == theStatusOnly {
			continue
		}
		changed := stateChanged{[]string{c.part}, now}
		if state.push(changed, &list, c.part); c.to == anyone {
			state.push(changed, &list, anyPart)
		}
	}
	jobs := list.jobs()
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

func (p *pipeline) welcomes(to *subscribedTo, missed push, list *triggered) {
	is := to.list.Load()
	if is == p.welcomed[to] {
		return
	}
	for _, t := range is.without(p.welcomed[to]) {
		t.hear(missed, list)
	}
	p.welcomed[to] = is
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Close()
}
