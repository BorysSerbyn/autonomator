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
	woken  map[*Hook]bool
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

func (p *pipeline) runNowAndWait(ctx context.Context, hooks ...*Hook) error {
	return p.runAndWait(ctx, byHandNow(hooks))
}

func (p *pipeline) runAndWait(ctx context.Context, dues []dispatch.Due) error {
	return p.disp.Awaiting(ctx, dues)(ctx)
}

func (p *pipeline) sync(ctx context.Context) {
	g := p.a.graph
	for _, name := range p.disp.Waiting() {
		if n := g.automation(name); p.hook(name) == nil || n != nil && !hasFile(n) {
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

func (p *pipeline) hook(name string) *Hook { return p.a.graph.hook(name) }

func (p *pipeline) firstWakes() []dispatch.Due {
	p.mu.Lock()
	defer p.mu.Unlock()
	was, now := p.woken, time.Now()
	p.woken = map[*Hook]bool{}
	var dues []dispatch.Due
	for _, h := range p.a.graph.ownHooks() {
		if t := h.Trigger(); t.Stream == stateChanges {
			if p.woken[h] = true; !was[h] && h.hasToRun() {
				ev := occurrence.Observed{ID: now.Format(time.RFC3339Nano) + " " + h.Name, Type: t.Event, At: now, Stream: stateChanges}
				dues = append(dues, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, ev), Staleness: dispatch.NeverStale, Parallel: true, Batch: true, Newest: true})
			}
		}
	}
	return dues
}

func streamRuns(a *App, heard map[string]bool) []streams.Run {
	var want []streams.Run
	for _, o := range installed[*Stream](a.graph) {
		def := o.definition.Load()
		if def == nil || !o.reviewOf(def).Trusted || !heard[o.name] || o.appHeldClosed() != "" || a.graph.unready(o) != nil || len(statustree.Unmet([]statustree.Node{o})) > 0 {
			continue
		}
		b, _ := json.Marshal(def.Approval)
		want = append(want, streams.Run{Stream: def.Stream(a.openProgram(def)), Key: string(b) + def.Mode})
	}
	return want
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time) {
	if stream != stateChanges {
		p.disp.SubmitAll(ctx, p.ownDues(stream, evs))
	}
	for _, ev := range evs {
		var dues []dispatch.Due
		for _, n := range all[*automation](p.a.graph) {
			dues = append(dues, n.heard(stream, ev, now, p.disp.Busy(n.name))...)
		}
		p.disp.SubmitAll(ctx, dues)
		if t, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
			p.ticked(t.At)
		}
	}
}

func (p *pipeline) startsWhatsLeft(name string) {
	if n := p.a.graph.automation(name); n != nil && p.ctx.Err() == nil && !p.disp.Busy(name) {
		p.disp.SubmitAll(p.ctx, n.leftToDo(time.Now()))
	}
}

func (p *pipeline) ownDues(stream string, evs []occurrence.Observed) []dispatch.Due {
	var dues []dispatch.Due
	for _, h := range p.a.graph.ownHooks() {
		if occ, reached := h.reachedBy(stream, evs); reached && h.hasToRun() {
			dues = append(dues, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: true, Batch: true, Newest: onlySaysItMoved(stream), OnlyIdle: stream == theClock})
		}
	}
	return dues
}

func onlySaysItMoved(stream string) bool {
	return stream == stateChanges || stream == watchingTheStatus
}

func (p *pipeline) heardChanges(ctx context.Context, keys []string) (ran func(ctx context.Context) error) {
	if len(keys) == 0 {
		return nil
	}
	now := time.Now()
	evs := make([]occurrence.Observed, len(keys))
	for i, key := range keys {
		evs[i] = occurrence.Observed{ID: now.Format(time.RFC3339Nano) + " " + key, Type: key, At: now, Stream: stateChanges}
	}
	dues := p.ownDues(stateChanges, evs)
	if slices.Contains(keys, (&appNode{}).Key()) {
		dues = append(dues, p.firstWakes()...)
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
	name, g := d.Hook(), p.a.graph
	h := p.hook(name)
	switch {
	case h == nil:
		logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
		return notRun(g.app, d, fmt.Errorf("%s isn't installed", name))
	case h.theAppsOwn():
		return g.runOwn(ctx, h, d)
	}
	n, err := g.automationNamed(name)
	if err != nil {
		return notRun(g.app, d, err)
	}
	if d.Run == nil && !d.Occurrence.CatchesUp() && n.assess().standing() < inactive {
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		_ = notRun(g.app, d, fmt.Errorf("%s was no longer due to run once its turn came", name))
		return nil
	}
	return g.letThrough(ctx, p.takeTurn, n, d)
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
	p.disp.Wait()
}
