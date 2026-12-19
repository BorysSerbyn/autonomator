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
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type pipeline struct {
	a         *App
	ctx       context.Context
	disp      *dispatch.Dispatcher
	clock     *clock.Clock
	runner    *streams.Runner
	wake      *waker
	mu        sync.Mutex
	listening map[string][]*automation
	given     map[string]bool
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, wake: newWaker(), listening: map[string][]*automation{}, given: map[string]bool{}}
	p.runner = &streams.Runner{StatePath: a.Layout.StreamState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: p.heard,
		FailuresChanged: func() { p.runNow(ctx, p.hook(readingStreams)) }}
	p.runner.Load(func(why error) error {
		return a.Layout.setAside(a.Layout.StreamState(), false, "stream-state.json couldn't be read, so the streams started afresh and events may be acted on again: "+why.Error())
	})
	a.graph.streams.Store(p.runner)
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued}
	p.clock = &clock.Clock{StatePath: a.Layout.SchedulerState(), Disp: p.disp, CameDue: func(hook string, at []time.Time) {
		if err := a.change(&cameDue{Name: hook, At: at}); err != nil {
			logf("%s: could not open the times it came due: %v", hook, err)
		}
	}}
	return p
}

func (p *pipeline) tick(ctx context.Context, ps *pass) error {
	clocked := slices.Clone(ps.clocked)
	for _, h := range p.a.graph.ownHooks() {
		if h.Trigger().Schedule != "" {
			clocked = append(clocked, clock.Hook{Name: h.Name, Trigger: h.Trigger().Trigger, On: true, Parallel: true})
		}
	}
	return p.clock.Tick(ctx, clocked, ps.now)
}

func (p *pipeline) runNow(ctx context.Context, hooks ...*Hook) {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale, Parallel: !h.Queued(), Batch: true}
	}
	p.disp.SubmitAll(ctx, dues)
}

func (p *pipeline) askNowAndWait(ctx context.Context, h *Hook, names []string) {
	asked := time.Now()
	evs := make([]occurrence.Observed, len(names))
	for i, name := range names {
		evs[i] = occurrence.Observed{ID: name, Type: askedCheck, At: asked}
	}
	var wg sync.WaitGroup
	wg.Go(func() { h.ranSince(ctx, asked) })
	p.disp.SubmitAll(ctx, []dispatch.Due{{Occurrence: occurrence.Of(h.Name, occurrence.Manual, evs...), Staleness: dispatch.NeverStale, Parallel: !h.Queued(), Batch: true}})
	wg.Wait()
}

func (p *pipeline) runNowAndWait(ctx context.Context, hooks ...*Hook) {
	asked := time.Now()
	var wg sync.WaitGroup
	for _, h := range hooks {
		wg.Go(func() { h.ranSince(ctx, asked) })
	}
	p.runNow(ctx, hooks...)
	wg.Wait()
}

func (p *pipeline) sync(ctx context.Context, a *App, ps *pass) {
	p.hold(ps)
	want, err := streamRuns(a, ps.listening)
	if err != nil {
		logf("streams: %v", err)
		return
	}
	p.runner.Sync(ctx, append(want, p.a.graph.ownStreams()...))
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

func streamRuns(a *App, listening map[string][]*automation) ([]streams.Run, error) {
	all, _, err := a.Streams()
	if err != nil {
		return nil, err
	}
	var want []streams.Run
	for _, found := range all {
		o, _ := known(a.graph, &Stream{name: found.Name()})
		if len(listening[found.Name()]) == 0 || a.streamHeld(o) != "" || problem.Blocking(o.Problems()) != nil || len(statustree.Unmet(o.Below())) > 0 {
			continue
		}
		if r := o.review(); r.Trusted {
			b, _ := json.Marshal(r.Approval)
			want = append(want, streams.Run{Stream: found.Stream(a.openProgram(found)), Key: string(b) + found.Mode})
		}
	}
	return want, nil
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time) {
	p.ownHeard(ctx, stream, evs)
	for _, ev := range evs {
		p.mu.Lock()
		targets := p.listening[stream]
		p.mu.Unlock()
		for _, n := range targets {
			r := n.action.Load()
			if !r.hears(ev) {
				continue
			}
			if r.c.Expect.Set() {
				if err := p.clock.Heard(n.name, r.c.Expect, ev.At); err != nil {
					logf("%s: couldn't keep that it heard %s: %v", n.name, ev.ID, err)
				}
			}
			if due, ok := r.offer(p.a.graph.current(), ev, now); ok {
				p.disp.Submit(ctx, due)
			}
		}
	}
}

func (p *pipeline) ownHeard(ctx context.Context, stream string, evs []occurrence.Observed) {
	for _, h := range p.a.graph.ownHooks() {
		reaching := slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !ev.Reaches(h.Name) })
		if t := h.Trigger(); t.On != nil && t.On.Stream == stream && len(reaching) > 0 {
			p.disp.Submit(ctx, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, reaching...), Staleness: t.Staleness, Parallel: !h.Queued(), Batch: true, Newest: t.Newest})
		}
	}
}

func (p *pipeline) heardChanges(ctx context.Context, keys []string) {
	now := time.Now()
	for _, key := range keys {
		stream := changesTo(key)
		p.ownHeard(ctx, stream, []occurrence.Observed{{ID: now.Format(time.RFC3339Nano), Type: "changed", At: now, Stream: stream}})
	}
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) {
	name := d.Hook()
	h := p.hook(name)
	switch {
	case h == nil:
		logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
		askedBy(d).answer(nil, fmt.Errorf("%s isn't installed", name))
		return
	case d.Asked == nil && !p.gives(name) && !slices.Contains(p.a.graph.ownHooks(), h):
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		return
	}
	a, last := p.a.graph.current(), h.LastRun()
	h.run(ctx, a, d, a.hookRan(name, d.Occurrence))
	if h.LastRun() == last {
		return
	}
	if ended := time.Now(); slices.Contains(p.a.graph.ownHooks(), h) {
		p.ownHeard(ctx, name, []occurrence.Observed{{ID: ended.Format(time.RFC3339Nano), Type: "ran", At: ended, Stream: name}})
	}
	p.wake.poke()
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if h := p.hook(d.Hook()); h != nil {
		h.action().Missed(p.a.graph.current(), d, late)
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
		writeStatus(p.a, d.Hook(), forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
	}
}

func (p *pipeline) drop(name, why string) int {
	dropped := p.disp.Drop(name)
	for _, d := range dropped {
		ask := askedBy(d)
		ask.answer(nil, errors.New(why))
		if d.QueuedAt != nil && ask.shows(d.Occurrence) {
			recordRun(p.a.graph.current(), d.Occurrence, stoppedWaiting(d.QueuedAt, why))
		}
	}
	return len(dropped)
}

func (p *pipeline) ask(x *Automation, occ occurrence.Actual, ask *runAsk) {
	c, err := p.a.graph.current().RunConfig(x)
	p.disp.Submit(p.ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: err != nil || !c.Queued, Asked: ask})
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
