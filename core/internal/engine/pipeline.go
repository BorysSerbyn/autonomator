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
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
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
	reload    func() (*App, error)
	disp      *dispatch.Dispatcher
	clock     *clock.Clock
	runner    *streams.Runner
	limit     *dispatch.Limiter
	wake      func()
	gatherers map[string]*gatherer
	mu        sync.Mutex
	listening map[string][]listener
}

type listener struct {
	x  *Automation
	on hooks.On
	c  RunConfig
}

func newPipeline(ctx context.Context, a *App, reload func() (*App, error)) *pipeline {
	p := &pipeline{a: a, reload: reload, listening: map[string][]listener{}, limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor, Started: a.startedSince}}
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
	for name, gt := range p.gatherers {
		clocked = append(clocked, clock.Hook{Name: name, Trigger: gt.trigger(), On: true, Parallel: true})
	}
	return p.clock.Tick(ctx, clocked, ps.now)
}

func (p *pipeline) gathers(gatherers []*gatherer) {
	p.gatherers = map[string]*gatherer{}
	for _, gt := range gatherers {
		p.gatherers[gt.clockName()] = gt
	}
}

func (p *pipeline) gatherAll(ctx context.Context) {
	p.gatherNow(ctx, func(*gatherer) bool { return true })
}

func (p *pipeline) gatherEvery(ctx context.Context) {
	p.gatherNowAndWait(ctx, func(*gatherer) bool { return true })
}

func (p *pipeline) gatherOwning(ctx context.Context) {
	p.gatherNowAndWait(ctx, func(gt *gatherer) bool { return gt.owns })
}

func (p *pipeline) gatherNowAndWait(ctx context.Context, which func(gt *gatherer) bool) {
	var wg sync.WaitGroup
	for _, gt := range p.gatherers {
		if which(gt) {
			wg.Go(func() { p.gather(ctx, gt) })
		}
	}
	wg.Wait()
}

func (p *pipeline) gatherDue(ctx context.Context) {
	p.gatherNow(ctx, func(gt *gatherer) bool { return gt.due.Load() })
}

func (p *pipeline) gatherNow(ctx context.Context, which func(gt *gatherer) bool) {
	var dues []dispatch.Due
	for name, gt := range p.gatherers {
		if which(gt) {
			dues = append(dues, dispatch.Due{Occurrence: occurrence.At(name, occurrence.Manual, time.Now()), Staleness: gt.every, Parallel: true, Batch: true})
		}
	}
	p.disp.SubmitAll(ctx, dues)
}

func (p *pipeline) gather(ctx context.Context, gt *gatherer) {
	a, err := p.reload()
	if err != nil {
		logf("%s: %v", gt.clockName(), err)
		return
	}
	gt.Gather(ctx, a)
	if p.wake != nil {
		p.wake()
	}
}

func (p *pipeline) sync(ctx context.Context, a *App, listening map[string][]listener) {
	want, err := streamRuns(a, listening)
	if err != nil {
		logf("streams: %v", err)
		return
	}
	p.mu.Lock()
	p.listening = listening
	p.mu.Unlock()
	p.runner.Sync(ctx, want)
}

func streamRuns(a *App, listening map[string][]listener) ([]streams.Run, error) {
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
		for _, l := range targets {
			if l.on.Matches(ev.Type) {
				p.offer(ctx, l, ev, now)
			}
		}
	}
}

func (p *pipeline) offer(ctx context.Context, l listener, ev occurrence.Observed, now time.Time) {
	name := l.x.Name()
	occ := occurrence.Of(name, occurrence.OnEvent, ev)
	if late, stale := occ.Stale(now, l.c.Staleness); stale {
		why := fmt.Sprintf("it happened %s ago, past its staleness (%s)", late.Round(time.Second), settings.DurationText(l.c.Staleness))
		logf("%s: dropped %s event %s: %s", name, ev.Type, ev.ID, why)
		if l.c.StandsAlone {
			recordMissed(p.a, l.x, occ, droppedRun("not run: "+why))
		}
		return
	}
	p.disp.Submit(ctx, dueOf(l.c, occ))
}

func (p *pipeline) hook(name string) (*App, *Automation, RunConfig, error) {
	a, err := p.reload()
	if err != nil {
		return p.a, nil, RunConfig{}, err
	}
	x, err := a.Runnable(name)
	if err != nil {
		return a, nil, RunConfig{}, err
	}
	c, err := a.RunConfig(x)
	return a, x, c, err
}

func paused(a *App, x *Automation, c RunConfig, occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if !c.Enabled {
		return "it's paused"
	}
	return x.trigger.stream().paused(a)
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) {
	name := d.Hook()
	if gt := p.gatherers[name]; gt != nil {
		p.gather(ctx, gt)
		return
	}
	a, x, c, err := p.hook(name)
	fail := func(err error) {
		logf("%s: %v", name, err)
		run := runOutcome(d.Occurrence.At(), time.Now(), nil, err)
		run.QueuedAt = d.QueuedAt
		recordRun(a, x, d.Occurrence, run, nil)
	}
	if err != nil {
		fail(err)
		return
	}
	if why := paused(a, x, c, d.Occurrence); why != "" {
		p.disp.Drop(name, time.Now())
		logf("%s: dropped %s and what waited after it: %s", name, d.Occurrence.ID(), why)
		if d.QueuedAt != nil {
			recordRun(a, x, d.Occurrence, stoppedWaiting(d.QueuedAt, "not run: "+why+" while it waited for its turn"), nil)
		}
		return
	}
	if ctx.Err() != nil {
		logf("%s: %s %s", name, notStartedReason, d.Occurrence.ForText())
		recordMissed(a, x, d.Occurrence, droppedRun(notStartedReason))
		return
	}
	occ, ok := p.admit(a, x, c, d.Occurrence)
	if !ok {
		return
	}
	if !untilFullyAwake(ctx, name) {
		fail(errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)"))
		return
	}
	logf("%s: running %s", name, occ.ForText())
	res, err := a.Run(ctx, x, RunOptions{Occurrence: occ, QueuedAt: d.QueuedAt, StaleAfter: occ.At().Add(c.Staleness), Log: logWriter{name}})
	switch {
	case errors.Is(err, ErrStopped):
		p.disp.Drop(name, time.Now())
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, res.Line)
	}
}

func (p *pipeline) admit(a *App, x *Automation, c RunConfig, occ occurrence.Actual) (occurrence.Actual, bool) {
	if !x.trigger.rateLimited() {
		return occ, true
	}
	name := x.Name()
	fresh, stale := occ.Split(time.Now(), c.Staleness)
	if !stale.Empty() {
		recordMissed(a, x, stale, droppedRun("not run: it went stale waiting for its turn"))
	}
	if fresh.Empty() {
		logf("%s: dropped %s: it went stale waiting for its turn", name, occ.ID())
		return occ, false
	}
	switch adm, n := p.limit.Admit(name, c.Rate, time.Now()); adm {
	case dispatch.OverRate:
		logf("%s: dropped %s: it already ran %d times in the last hour (its rate)", name, fresh.ID(), c.Rate)
		recordMissed(a, x, fresh, droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)))
		return fresh, false
	case dispatch.Pause:
		p.pause(a, x, fresh, n, c.Rate, true)
		return fresh, false
	}
	return fresh, true
}

func (p *pipeline) overflowed(a *App, x *Automation, c RunConfig, occ occurrence.Actual) {
	if !x.trigger.rateLimited() {
		return
	}
	if adm, n := p.limit.Admit(x.Name(), c.Rate, time.Now()); adm == dispatch.Pause {
		p.pause(a, x, occ, n, c.Rate, false)
	}
}

func (p *pipeline) pause(a *App, x *Automation, occ occurrence.Actual, n, rate int, loop bool) {
	name := x.Name()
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
	p.disp.Drop(name, time.Now())
	p.mu.Lock()
	for w, ls := range p.listening {
		p.listening[w] = slices.DeleteFunc(slices.Clone(ls), func(l listener) bool { return l.x.Name() == name })
	}
	p.mu.Unlock()
	if p.wake != nil {
		p.wake()
	}
	now := time.Now()
	recordRun(a, x, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why.String()}, nil)
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	name, occ := d.Hook(), d.Occurrence
	if p.gatherers[name] != nil {
		return
	}
	a, x, c, err := p.hook(name)
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID(), dispatch.MaxPending)
		if err == nil {
			recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
			p.overflowed(a, x, c, occ)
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

func (p *pipeline) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
		return
	}
	logf("%s: queued behind another run %s", d.Hook(), d.Occurrence.ForText())
	writeStatus(p.a, d.Hook(), forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
