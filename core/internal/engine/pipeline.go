package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	judges   func() error
	welcomed *subscribers
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, ticked: func(time.Time) {}}
	p.runner = &streams.Runner{Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.writer.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Full: p.full, Queued: p.queued, Freed: p.startsWhatsLeft}
	return p
}

func (p *pipeline) runAndWait(ctx context.Context, dues []dispatch.Due) error {
	return p.disp.Awaiting(ctx, dues)(ctx)
}

func (p *pipeline) sync(ctx context.Context) {
	g := p.a.graph
	for _, name := range p.disp.Waiting() {
		if name == workingOutTheStatus {
			continue
		}
		if n := g.automation(name); p.a.graph.hook(name) == nil || n != nil && !hasFile(n) {
			p.drop(name, name+" is no longer installed")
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

func (g *graph) appHooks() []appHook {
	var out []appHook
	for _, n := range all[thing](g) {
		out = append(out, n.tendedBy().hooks...)
	}
	return out
}

func (g *graph) hooks(yield func(Hook) bool) {
	for _, n := range g.exists.All() {
		if x, is := n.(*automation); is && !yield(x.automator) {
			return
		}
		if of, tended := n.(thing); tended {
			for _, h := range of.tendedBy().hooks {
				if !yield(h) {
					return
				}
			}
		}
	}
}

func (g *graph) hook(name string) Hook {
	for h := range g.hooks {
		if h.Name() == name {
			return h
		}
	}
	return nil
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
	to := p.a.graph.subscribedTo(stream)
	for _, keeper := range []Hook{p.a.graph.theApp().told.keeper, to.keeper} {
		if keeper != nil && p.disp.OnceIdle(ctx, keeper.Name()) != nil {
			return
		}
	}
	p.push(to, happened{stream, evs})
	for _, ev := range evs {
		if t, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
			p.ticked(t.At)
		}
	}
}

func (p *pipeline) push(to *subscribedTo, is push) {
	var list triggered
	to.push(is, &list, anyPart)
	p.disp.SubmitAll(p.ctx, list.due(p.disp.Busy))
}

func (p *pipeline) pushed(is snapshotTaken) { p.push(p.a.graph.subscribedTo(string(theStatus)), is) }

func (p *pipeline) startsWhatsLeft(name string) {
	if n := p.a.graph.automation(name); n != nil && p.ctx.Err() == nil && !p.disp.Busy(name) {
		p.disp.SubmitAll(p.ctx, n.nextToCatchUp())
	}
}

func (p *pipeline) begin() (settled func(ctx context.Context) error) {
	app := p.a.graph.theApp()
	keeps := app.told.keeper.on()
	app.told.list.Store(&subscribers{of: map[string][]trigger{}, to: map[string][]trigger{anyPart: keeps}})
	p.a.graph.writer.onceWritten(p.heardChanges)
	var list triggered
	for _, t := range keeps {
		t.hear(stateChanged{[]string{justSubscribed}, time.Now()}, &list)
	}
	return p.disp.Awaiting(p.ctx, append(list.due(p.disp.Busy), statusDue()))
}

func (p *pipeline) heardChanges(parts []string, shown bool) (heeded func(ctx context.Context) error) {
	var list triggered
	state, now := &p.a.graph.theApp().told, time.Now()
	if is := state.list.Load(); is != p.welcomed {
		for _, t := range is.without(p.welcomed) {
			t.hear(stateChanged{[]string{justSubscribed}, now}, &list)
		}
		p.welcomed = is
	}
	for _, part := range parts {
		changed := stateChanged{[]string{part}, now}
		if state.push(changed, &list, part); shown {
			state.push(changed, &list, anyPart)
		}
	}
	dues := list.due(p.disp.Busy)
	if shown {
		dues = append(dues, statusDue())
	}
	ended := p.disp.Awaiting(p.ctx, dues)
	return func(ctx context.Context) error {
		if err := ended(ctx); ctx.Err() != nil {
			return err
		}
		return nil
	}
}

const workingOutTheStatus = "work out the status"

func statusDue() dispatch.Due {
	return dispatch.Due{Occurrence: occurrence.At(workingOutTheStatus, occurrence.OnEvent, time.Now()), Staleness: dispatch.NeverStale, Parallel: true, Batch: true, Keeps: 1, Turn: dispatch.Showing}
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) error {
	name := d.Hook()
	if name == workingOutTheStatus {
		if p.judges == nil {
			return nil
		}
		return p.judges()
	}
	if h := p.a.graph.hook(name); h != nil {
		return h.Act(ctx, d)
	}
	if d.Turn != dispatch.Anytime {
		return nil
	}
	logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
	return notRun(p.a, d, fmt.Errorf("%s isn't installed", name))
}

func (p *pipeline) full(d dispatch.Due) {
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if n := p.a.graph.automation(d.Hook()); n != nil {
		if def := n.runnable(); def != nil {
			n.hasTooMany(def, d.Occurrence)
		}
	}
}

func (p *pipeline) queued(d dispatch.Due) {
	if n := p.a.graph.automation(d.Hook()); d.QueuedAt == nil || n != nil && n.ranAlready(d.Occurrence) {
		return
	}
	logf("%s: queued behind another run %s", d.Hook(), d.Occurrence.ForText())
	ask := askedBy(d)
	ask.begin()
	if ask.shows(d.Occurrence) {
		run := runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}
		writeStatus(p.a, d.Hook(), history.Entry{Run: forOccurrence(run, d.Occurrence), Events: d.Occurrence.Observed()})
	}
}

func (p *pipeline) drop(name, why string) int {
	dropped := p.disp.Drop(name)
	for _, d := range dropped {
		_ = notRun(p.a.graph.app, d, errors.New(why))
	}
	return len(dropped)
}

func (p *pipeline) ask(def *automationDefinition, occ occurrence.Actual, ask *runAsk) {
	p.disp.Submit(p.ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: !def.Config.Queued, Run: ask})
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Close()
}
