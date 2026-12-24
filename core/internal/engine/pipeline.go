package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	disp      *dispatch.Dispatcher
	runner    *streams.Runner
	wake      *waker
	mu        sync.Mutex
	listening map[string][]*automation
	given     map[string]bool
	inCatchUp map[string]bool
	woken     map[*Hook]bool
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, wake: newWaker(), listening: map[string][]*automation{}, given: map[string]bool{}, inCatchUp: map[string]bool{}}
	p.runner = &streams.Runner{Awake: sysenv.FullyAwake, Slept: sysenv.Slept, Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second,
		Log: logf, Heard: p.heard, State: a.graph.streamRead, StreamLog: a.graph.streamLog, Change: func(stream string, r streams.Read) []occurrence.Observed {
			c := &streamReading{Name: stream, Read: r}
			if err := a.graph.loop.apply(c); err != nil {
				logf("stream %s: %v", stream, err)
			}
			return c.fresh
		}}
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued}
	return p
}

func (p *pipeline) tick(ctx context.Context, ps *pass) {
	g := p.a.graph
	clocked := slices.Clone(ps.clocked)
	for _, h := range g.ownHooks() {
		if t := h.Trigger(); t.schedule() != "" {
			clocked = append(clocked, clock.Hook{Name: h.Name, Trigger: occurrence.Trigger{Schedule: t.schedule(), Staleness: dispatch.NeverStale, Batch: true}, On: true, Parallel: true, Skips: true})
		}
	}
	for i, c := range clocked {
		clocked[i].Busy = p.disp.Busy(c.Name)
	}
	t := g.tick(clocked, ps.now)
	for _, m := range t.Missed {
		p.disp.Missed(m.Due, m.Late)
	}
	p.disp.SubmitAll(ctx, t.Due)
	p.catchUp(ctx)
}

func (p *pipeline) runNowAndWait(ctx context.Context, hooks ...*Hook) error {
	return p.runAndWait(ctx, byHandNow(hooks))
}

func (p *pipeline) runAndWait(ctx context.Context, dues []dispatch.Due) error {
	return p.disp.Awaiting(ctx, dues)(ctx)
}

func (p *pipeline) sync(ctx context.Context, a *App, ps *pass) {
	p.hold(ps)
	for _, name := range p.disp.Waiting() {
		if n := p.a.graph.automation(name); p.hook(name) == nil || n != nil && !hasFile(n) {
			p.drop(name, name+" is no longer installed")
		}
	}
	own, stopped := p.a.graph.ownStreams()
	p.runner.Sync(ctx, append(streamRuns(a, ps.listening), own...))
	if err := p.a.graph.loop.apply(stopped...); err != nil {
		logf("streams: %v", err)
	}
}

func (p *pipeline) hold(ps *pass) {
	p.mu.Lock()
	p.given, p.listening = ps.given, ps.listening
	p.mu.Unlock()
}

func (p *pipeline) hook(name string) *Hook { return p.a.graph.hook(name) }

func (p *pipeline) gives(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.given[name]
}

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

func streamRuns(a *App, listening map[string][]*automation) []streams.Run {
	var want []streams.Run
	for _, o := range installed[*Stream](a.graph) {
		def := o.definition.Load()
		if def == nil || len(listening[o.name]) == 0 || o.appHeldClosed() != "" || problem.Blocking(statustree.VerdictOf(o).Problems) != nil || len(statustree.Unmet(o.Below())) > 0 || a.graph.unready(o) != nil {
			continue
		}
		if o.reviewOf(def).Trusted {
			b, _ := json.Marshal(def.Approval)
			want = append(want, streams.Run{Stream: def.Stream(a.openProgram(def)), Key: string(b) + def.Mode})
		}
	}
	return want
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time) {
	p.ownHeard(ctx, stream, evs)
	for _, ev := range evs {
		p.mu.Lock()
		targets := p.listening[stream]
		p.mu.Unlock()
		for _, n := range targets {
			def := n.runnable()
			if def == nil || def.On == nil || !def.hears(ev) {
				continue
			}
			if def.Config.Expect.Set() {
				if err := p.a.graph.loop.apply(&heardExpected{Name: n.name, Expect: def.Config.Expect, At: ev.At}); err != nil {
					logf("%s: couldn't keep that it heard %s: %v", n.name, ev.ID, err)
				}
			}
			if due, ok := n.offer(def, ev, now); ok {
				p.disp.Submit(ctx, due)
			}
		}
	}
}

func (p *pipeline) ownHeard(ctx context.Context, stream string, evs []occurrence.Observed) {
	if stream != stateChanges {
		p.disp.SubmitAll(ctx, p.ownDues(stream, evs))
	}
}

func (p *pipeline) ownDues(stream string, evs []occurrence.Observed) []dispatch.Due {
	var dues []dispatch.Due
	for _, h := range p.a.graph.ownHooks() {
		var reaching []occurrence.Observed
		for t, i := h.Trigger(), 0; t.Stream == stream && i < len(evs); i++ {
			if evs[i].Reaches(h.Name) && t.hears(stream, evs[i].Type) {
				reaching = append(reaching, evs[i])
			}
		}
		if len(reaching) > 0 && h.hasToRun() {
			dues = append(dues, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, reaching...), Staleness: dispatch.NeverStale, Parallel: true, Batch: true, Newest: onlySaysItMoved(stream)})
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
	defer p.settled(d)
	name, g := d.Hook(), p.a.graph
	h := p.hook(name)
	own := h != nil && h.theAppsOwn()
	switch {
	case h == nil:
		logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
		return notRun(g.app, d, fmt.Errorf("%s isn't installed", name))
	case d.Run == nil && !d.Occurrence.CatchesUp() && !p.gives(name) && !own:
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		_ = notRun(g.app, d, fmt.Errorf("%s was no longer due to run once its turn came", name))
		return nil
	}
	if !own {
		n, err := g.automationNamed(name)
		if err != nil {
			return notRun(g.app, d, err)
		}
		return g.letThrough(ctx, p.takeTurn, n, d)
	}
	return g.runOwn(ctx, h, d)
}

func (p *pipeline) settled(d dispatch.Due) {
	if d.Run == nil && d.Occurrence.CatchesUp() {
		p.caughtUpOne(d.Hook())
	}
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	defer p.settled(d)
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
		p.settled(d)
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
