package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const rateWindow = time.Hour

type pipeline struct {
	a         *App
	ctx       context.Context
	disp      *dispatch.Dispatcher
	clock     *clock.Clock
	runner    *streams.Runner
	limit     *dispatch.Limiter
	wake      func()
	mu        sync.Mutex
	listening map[string][]*admission
	admitting map[string]*admission
	catchUps  map[string]*catchUpLoop
	gatherers []*Hook
}

func newPipeline(ctx context.Context, a *App) *pipeline {
	p := &pipeline{a: a, ctx: ctx, listening: map[string][]*admission{}, admitting: map[string]*admission{}, catchUps: map[string]*catchUpLoop{},
		limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor, Started: a.startedSince}}
	p.runner = &streams.Runner{StatePath: a.Layout.StreamState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: p.heard}
	p.runner.Load()
	p.disp = &dispatch.Dispatcher{Ctx: ctx, Run: p.run, Missed: p.missed, Queued: p.queued}
	p.clock = &clock.Clock{StatePath: a.Layout.SchedulerState(), Disp: p.disp}
	return p
}

func (a *App) startedSince(name string, since time.Time) []time.Time {
	var at []time.Time
	_ = history.Scan(a.Layout.History(), name, since, func(b history.Brief) {
		if b.Outcome.Started() {
			at = append(at, b.StartedAt)
		}
	})
	return at
}

func dueOf(c RunConfig, occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: c.Staleness, Parallel: !c.Queued, Batch: c.Batch}
}

func (p *pipeline) tick(ctx context.Context, ps *pass) error {
	clocked := slices.Clone(ps.clocked)
	for _, h := range p.gatherers {
		clocked = append(clocked, clock.Hook{Name: h.Name, Trigger: h.Trigger.Trigger, On: true, Parallel: true})
	}
	return p.clock.Tick(ctx, clocked, ps.now)
}

func (p *pipeline) runNow(ctx context.Context, hooks ...*Hook) {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now()), Staleness: h.Trigger.Staleness, Parallel: !h.Queued, Batch: true}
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
	p.runner.Sync(ctx, want)
}

func (p *pipeline) hold(ps *pass) {
	p.mu.Lock()
	p.admitting, p.listening = ps.admitting, ps.listening
	p.mu.Unlock()
}

func (p *pipeline) hook(name string) *Hook { return p.a.held().hook(name) }

func (p *pipeline) admission(name string) *admission {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.admitting[name]
}

func streamRuns(a *App, listening map[string][]*admission) ([]streams.Run, error) {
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
	for _, ev := range evs {
		p.mu.Lock()
		targets := p.listening[stream]
		p.mu.Unlock()
		for _, r := range targets {
			if r.x.On().Matches(ev.Type) {
				r.offer(ctx, ev, now)
			}
		}
	}
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) {
	name := d.Hook()
	h, r := p.hook(name), p.admission(name)
	switch {
	case h == nil:
		logf("%s: not run %s: it's no longer installed", name, d.Occurrence.ForText())
		askedBy(d).answer(nil, fmt.Errorf("%s isn't installed", name))
		return
	case d.Asked != nil:
	case r != nil:
		occ, ok := r.admit(ctx, d)
		if !ok {
			return
		}
		d.Occurrence = occ
	case !slices.Contains(p.gatherers, h):
		logf("%s: not run %s: it's no longer given to the clock or a stream", name, d.Occurrence.ForText())
		return
	}
	a := p.a.held().current()
	h.run(ctx, a, d, a.hookRan(name, d.Occurrence))
	if p.wake != nil {
		p.wake()
	}
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	if ask := askedBy(d); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, d.Hook()))
		return
	}
	if r := p.admission(d.Hook()); r != nil {
		r.Missed(d, late)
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
			recordRun(p.a.held().current(), nil, d.Occurrence, stoppedWaiting(d.QueuedAt, why), nil)
		}
	}
	return len(dropped)
}

func (p *pipeline) ask(x *Automation, occ occurrence.Actual, ask *runAsk) {
	c, err := p.a.held().current().RunConfig(x)
	p.disp.Submit(p.ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: err != nil || !c.Queued, Asked: ask})
}

type admission struct {
	p *pipeline
	a *App
	x *Automation
	c RunConfig
}

func (r *admission) offer(ctx context.Context, ev occurrence.Observed, now time.Time) {
	name, c := r.x.Name(), r.c
	occ := occurrence.Of(name, occurrence.OnEvent, ev)
	if late, stale := occ.Stale(now, c.Staleness); stale {
		why := fmt.Sprintf("it happened %s ago, past its staleness (%s)", late.Round(time.Second), settings.DurationText(c.Staleness))
		logf("%s: dropped %s event %s: %s", name, ev.Type, ev.ID, why)
		if c.StandsAlone {
			recordMissed(r.a, r.x, occ, droppedRun("not run: "+why))
		}
		return
	}
	r.p.disp.Submit(ctx, dueOf(c, occ))
}

func (r *admission) paused(occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if on, err := r.a.Enabled(r.x); err == nil && !on {
		return "it's paused"
	}
	return r.x.trigger.stream().paused(r.a)
}

func (r *admission) admit(ctx context.Context, d dispatch.Due) (occurrence.Actual, bool) {
	a, x, name := r.a, r.x, r.x.Name()
	if why := r.paused(d.Occurrence); why != "" {
		logf("%s: dropped %s and what waited after it: %s", name, d.Occurrence.ID(), why)
		r.p.drop(name, "not run: "+why+" while it waited for its turn")
		if d.QueuedAt != nil {
			recordRun(a, x, d.Occurrence, stoppedWaiting(d.QueuedAt, "not run: "+why+" while it waited for its turn"), nil)
		}
		return d.Occurrence, false
	}
	if ctx.Err() != nil {
		logf("%s: %s %s", name, notStartedReason, d.Occurrence.ForText())
		recordMissed(a, x, d.Occurrence, droppedRun(notStartedReason))
		return d.Occurrence, false
	}
	occ, ok := r.rated(d.Occurrence)
	if !ok {
		return occ, false
	}
	if !untilFullyAwake(ctx, name) {
		err := errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)")
		logf("%s: %v", name, err)
		run := runOutcome(d.Occurrence.At(), time.Now(), nil, err)
		run.QueuedAt = d.QueuedAt
		recordRun(a, x, d.Occurrence, run, nil)
		return occ, false
	}
	return occ, true
}

func (r *admission) rated(occ occurrence.Actual) (occurrence.Actual, bool) {
	a, x, c, name := r.a, r.x, r.c, r.x.Name()
	if len(occ.Observed()) > 0 {
		fresh, stale := occ.Split(time.Now(), c.Staleness)
		if !stale.Empty() {
			recordMissed(a, x, stale, droppedRun("not run: it went stale waiting for its turn"))
		}
		if fresh.Empty() {
			logf("%s: dropped %s: it went stale waiting for its turn", name, occ.ID())
			return occ, false
		}
		occ = fresh
	}
	switch adm, n := r.p.limit.Admit(name, c.Rate, time.Now()); adm {
	case dispatch.OverRate:
		logf("%s: dropped %s: it already ran %d times in the last hour (its rate)", name, occ.ID(), c.Rate)
		recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)))
		return occ, false
	case dispatch.Pause:
		r.pause(occ, n, true)
		return occ, false
	}
	return occ, true
}

func (r *admission) pause(occ occurrence.Actual, n int, loop bool) {
	a, x, rate, name := r.a, r.x, r.c.Rate, r.x.Name()
	cause := ""
	if loop {
		cause = "; its action may be setting it off again (a loop)"
	}
	why := said.F("paused: it was due to run %d times in the last hour, more than %d times its rate (%d an hour)%s. Resume it with `%s`",
		n, LoopFactor, rate, cause, said.Cmd(Hooks.Name(), "resume", name))
	logf("%s: %s", name, why)
	if err := a.SetEnabled(x, false); err != nil {
		logf("%s: couldn't pause it: %v", name, err)
	}
	p := r.p
	p.drop(name, "not run: "+why.String())
	p.mu.Lock()
	for w, rs := range p.listening {
		p.listening[w] = slices.DeleteFunc(slices.Clone(rs), func(l *admission) bool { return l.x.Name() == name })
	}
	delete(p.admitting, name)
	p.mu.Unlock()
	if p.wake != nil {
		p.wake()
	}
	now := time.Now()
	recordRun(a, x, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why.String()}, nil)
}

func (r *admission) Missed(d dispatch.Due, late time.Duration) {
	a, x, name, occ := r.a, r.x, r.x.Name(), d.Occurrence
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID(), dispatch.MaxPending)
		recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
		if adm, n := r.p.limit.Admit(name, r.c.Rate, time.Now()); adm == dispatch.Pause {
			r.pause(occ, n, false)
		}
		return
	}
	log, reason := occ.MissedText(late)
	logf("%s: %s", name, log)
	recordMissed(a, x, occ, runstatus.Run{StartedAt: occ.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func stoppedWaiting(queuedAt *time.Time, reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, QueuedAt: queuedAt, Outcome: runstatus.OutcomeStopped, Reason: reason}
}

func recordMissed(a *App, x *Automation, occ occurrence.Actual, run runstatus.Run) {
	if done, err := history.Recorded(a.Layout.History(), occ.Hook(), occ.Key(), occ.At().Add(-history.Day)); err != nil || done {
		return
	}
	recordRun(a, x, occ, run, nil)
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
