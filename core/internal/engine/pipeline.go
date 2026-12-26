package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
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
	a      *App
	ctx    context.Context
	disp   *dispatch.Dispatcher
	runner *streams.Runner
	ticked func(at time.Time)
	syncs  coalesced
	mu     sync.Mutex
	first  map[triggeredBy]bool
}

type triggeredBy struct {
	hook  Hook
	event string
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, ticked: func(time.Time) {}}
	p.runner = &streams.Runner{Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.loop.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued, Freed: p.startsWhatsLeft}
	return p
}

func (p *pipeline) runAndWait(ctx context.Context, dues []dispatch.Due) error {
	return p.disp.Awaiting(ctx, dues)(ctx)
}

func (p *pipeline) sync(ctx context.Context) {
	g := p.a.graph
	for _, name := range p.disp.Waiting() {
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
	if err := g.loop.apply(stopped...); err != nil {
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
		of, tended := n.(thing)
		if !tended {
			continue
		}
		for _, h := range of.tendedBy().hooks {
			if !yield(h) {
				return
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

func (p *pipeline) firstTriggers() []dispatch.Due {
	p.mu.Lock()
	defer p.mu.Unlock()
	was, now := p.first, time.Now()
	p.first = map[triggeredBy]bool{}
	var dues []dispatch.Due
	for _, h := range p.a.graph.appHooks() {
		for _, event := range h.standing() {
			by := triggeredBy{h, event}
			if p.first[by] = true; !was[by] {
				dues = append(dues, h.comesDue(aStateChange, stateChanges, []occurrence.Observed{stateChange(event, now)}, p.disp.Busy)...)
			}
		}
	}
	return dues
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
	p.disp.SubmitAll(ctx, p.triggered(theOutside, stream, evs))
	for _, ev := range evs {
		if t, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
			p.ticked(t.At)
		}
	}
}

func (p *pipeline) pushed(stream string, ev occurrence.Observed) {
	p.disp.SubmitAll(p.ctx, p.triggered(aSnapshot, stream, []occurrence.Observed{ev}))
}

func (p *pipeline) startsWhatsLeft(name string) {
	if n := p.a.graph.automation(name); n != nil && p.ctx.Err() == nil && !p.disp.Busy(name) {
		p.disp.SubmitAll(p.ctx, n.leftToDo(time.Now()))
	}
}

func (p *pipeline) triggered(by triggerKind, stream string, evs []occurrence.Observed) []dispatch.Due {
	var dues []dispatch.Due
	for h := range p.a.graph.hooks {
		dues = append(dues, h.comesDue(by, stream, evs, p.disp.Busy)...)
	}
	return dues
}

func stateChange(event string, now time.Time) occurrence.Observed {
	return occurrence.Observed{ID: now.Format(time.RFC3339Nano) + " " + event, Type: event, At: now, Stream: stateChanges}
}

func (p *pipeline) heardChanges(ctx context.Context, keys []string) (ran func(ctx context.Context) error) {
	if len(keys) == 0 {
		return nil
	}
	now := time.Now()
	evs := make([]occurrence.Observed, len(keys))
	for i, key := range keys {
		evs[i] = stateChange(key, now)
	}
	dues := p.triggered(aStateChange, stateChanges, evs)
	if slices.Contains(keys, (&appNode{}).Key()) {
		dues = append(dues, p.firstTriggers()...)
	}
	ended := p.disp.Awaiting(ctx, dues)
	return func(ctx context.Context) error {
		if err := ended(ctx); ctx.Err() != nil {
			return err
		}
		return nil
	}
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) error {
	name := d.Hook()
	if h := p.a.graph.hook(name); h != nil {
		return h.Act(ctx, d)
	}
	logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
	return notRun(p.a, d, fmt.Errorf("%s isn't installed", name))
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if n := p.a.graph.automation(d.Hook()); n != nil {
		if def := n.runnable(); def != nil {
			n.missed(def, d, late)
		}
	}
}

func (p *pipeline) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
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
