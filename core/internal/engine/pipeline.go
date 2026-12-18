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
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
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
	wake      func()
	mu        sync.Mutex
	listening map[string][]*automation
	given     map[string]bool
	catchUps  map[string]*catchUpLoop
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, listening: map[string][]*automation{}, given: map[string]bool{}, catchUps: map[string]*catchUpLoop{}}
	p.runner = &streams.Runner{StatePath: a.Layout.StreamState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: p.heard}
	p.runner.Load()
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued}
	p.clock = &clock.Clock{StatePath: a.Layout.SchedulerState(), Disp: p.disp, Skipped: func(hook string, at []time.Time) {
		if err := a.change(&cameDue{Name: hook, At: at}); err != nil {
			logf("%s: could not keep the times it was due and didn't run: %v", hook, err)
		}
	}}
	return p
}

func (p *pipeline) tick(ctx context.Context, ps *pass) error {
	clocked := slices.Clone(ps.clocked)
	for _, h := range p.a.held().ownHooks() {
		if h.Trigger().Schedule != "" {
			clocked = append(clocked, clock.Hook{Name: h.Name, Trigger: h.Trigger().Trigger, On: true, Parallel: true})
		}
	}
	if err := p.clock.Tick(ctx, clocked, ps.now); err != nil {
		return err
	}
	ticked := ps.now
	p.a.held().ticked.Store(&ticked)
	return nil
}

func (p *pipeline) runNow(ctx context.Context, hooks ...*Hook) {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now()), Staleness: h.Trigger().Staleness, Parallel: !h.Queued(), Batch: true}
	}
	p.disp.SubmitAll(ctx, dues)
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
	p.runner.Sync(ctx, append(want, p.a.held().ownStreams()...))
}

func (p *pipeline) hold(ps *pass) {
	p.mu.Lock()
	p.given, p.listening = ps.given, ps.listening
	p.mu.Unlock()
}

func (p *pipeline) hook(name string) *Hook { return p.a.held().hook(name) }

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
		x := StreamInstallation(found)
		if len(listening[found.Name]) == 0 || a.streamHeld(found) != "" {
			continue
		}
		if enabled, err := a.Enabled(x); err != nil || !enabled {
			continue
		}
		if r, err := a.Review(x); err == nil && r.Trusted && len(a.held().unmet(x.Dependencies(a))) == 0 {
			b, _ := json.Marshal(r.Approval)
			want = append(want, streams.Run{Stream: found, Key: string(b) + found.Mode, Invoke: func() (programs.Invocation, error) {
				inv, err := a.streamInvocation(found)
				inv.Log = logWriter{"stream " + found.Name}
				return inv, err
			}})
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
			if due, ok := n.action.Load().offer(p.a.held().current(), ev, now); ok {
				p.disp.Submit(ctx, due)
			}
		}
	}
}

func (p *pipeline) ownHeard(ctx context.Context, stream string, evs []occurrence.Observed) {
	for _, h := range p.a.held().ownHooks() {
		if t := h.Trigger(); t.On != nil && t.On.Stream == stream {
			heard := evs
			if t.Newest && len(evs) > 0 {
				heard = evs[len(evs)-1:]
			}
			p.disp.Submit(ctx, dispatch.Due{Occurrence: occurrence.Of(h.Name, occurrence.OnEvent, heard...), Staleness: t.Staleness, Parallel: !h.Queued(), Batch: true, Newest: t.Newest})
		}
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
	case d.Asked == nil && !p.gives(name) && !slices.Contains(p.a.held().ownHooks(), h):
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		return
	}
	a := p.a.held().current()
	h.run(ctx, a, d, a.hookRan(name, d.Occurrence))
	if ended := time.Now(); slices.Contains(p.a.held().ownHooks(), h) {
		p.ownHeard(ctx, name, []occurrence.Observed{{ID: ended.Format(time.RFC3339Nano), Type: "ran", At: ended, Stream: name}})
	}
	if p.wake != nil {
		p.wake()
	}
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if h := p.hook(d.Hook()); h != nil {
		h.action().Missed(p.a.held().current(), d, late)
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
			recordRun(p.a.held().current(), d.Occurrence, stoppedWaiting(d.QueuedAt, why))
		}
	}
	return len(dropped)
}

func (p *pipeline) ask(x *Automation, occ occurrence.Actual, ask *runAsk) {
	c, err := p.a.held().current().RunConfig(x)
	p.disp.Submit(p.ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: err != nil || !c.Queued, Asked: ask})
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
