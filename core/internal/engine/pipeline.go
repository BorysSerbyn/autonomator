package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a        *App
	ctx      context.Context
	disp     *dispatch.Dispatcher
	runner   *streams.Runner
	ticked   func(at time.Time)
	syncs    coalesced
	welcomed *subscribers
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, disp: a.graph.disp, ticked: func(time.Time) {}}
	p.runner = &streams.Runner{Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.writer.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp.RunsUnder(ctx)
	return p
}

func (p *pipeline) sync(ctx context.Context) {
	g := p.a.graph
	for _, name := range p.disp.Waiting() {
		if name == workingOutTheStatus {
			continue
		}
		if n := g.automation(name); p.a.graph.hook(name) == nil || n != nil && !hasFile(n) {
			g.drop(name, name+" is no longer installed")
		}
	}
	var stopped []Mutation
	_ = p.syncs.sinceAsked(func() error {
		var own []streams.Run
		own, stopped = g.ownStreams()
		p.runner.Sync(ctx, append(streamRuns(p.a, g.streamsHeard()), own...))
		return nil
	})
	if err := g.writer.apply(stopped...); err != nil {
		logf("streams: %v", err)
	}
}

func streamRuns(a *App, heard map[string]bool) []streams.Run {
	var want []streams.Run
	for _, o := range installed[*Stream](a.graph) {
		def := o.definition.Load()
		if def == nil || !o.reviewOf(def).Trusted || !heard[o.name] || o.appHeldClosed() != "" || a.graph.needsTakenIn(o) != nil || len(statustree.Unmet([]statustree.Node{o})) > 0 {
			continue
		}
		b, _ := json.Marshal(def.Approval)
		want = append(want, streams.Run{Stream: def.Stream(a.openProgram(def)), Key: string(b) + def.Mode})
	}
	return want
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed) {
	p.a.graph.heard(ctx, stream, evs...)
	for _, ev := range evs {
		if t, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
			p.ticked(t.At)
		}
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
	state, now := &p.a.graph.theApp().told, time.Now()
	if is := state.list.Load(); is != p.welcomed {
		for _, t := range is.without(p.welcomed) {
			t.hear(stateChanged{[]string{justSubscribed}, now}, &list)
		}
		p.welcomed = is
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

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Close()
}
