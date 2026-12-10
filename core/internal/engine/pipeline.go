package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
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
	mu        sync.Mutex
	listening map[string][]listener
}

type listener struct {
	x  *Hook
	on hooks.On
	c  RunConfig
}

func newPipeline(a *App, reload func() (*App, error)) *pipeline {
	p := &pipeline{a: a, reload: reload, listening: map[string][]listener{}, limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor}}
	p.runner = &streams.Runner{StatePath: a.Layout.StreamState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: p.heard}
	p.runner.Load()
	p.disp = &dispatch.Dispatcher{Run: p.run, Missed: p.missed, Queued: p.queued}
	p.clock = &clock.Clock{StatePath: a.Layout.SchedulerState(), Disp: p.disp}
	return p
}

func dueOf(c RunConfig, occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: c.Staleness, Parallel: !c.Queued, Batch: c.Batch}
}

func (p *pipeline) tick(ctx context.Context, ps *pass) error {
	return p.clock.Tick(ctx, ps.clocked, ps.now)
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
	ws, _, err := a.Streams()
	if err != nil {
		return nil, err
	}
	var want []streams.Run
	for _, w := range ws {
		x := StreamItem(w)
		if len(listening[w.Name]) == 0 {
			continue
		}
		if enabled, err := a.Enabled(x); err != nil || !enabled {
			continue
		}
		if r, err := a.Review(x); err == nil && r.Trusted && !blocked(a.Permissions(x)) {
			b, _ := json.Marshal(r.Approval)
			want = append(want, streams.Run{Stream: w, Key: string(b) + w.Mode, Invoke: func() (programs.Invocation, error) {
				inv, err := a.streamInvocation(w)
				inv.Log = logWriter{"stream " + w.Name}
				return inv, err
			}})
		}
	}
	return want, nil
}

func (p *pipeline) heard(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time) {
	p.mu.Lock()
	targets := p.listening[stream]
	p.mu.Unlock()
	for _, ev := range evs {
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

func (p *pipeline) hook(name string) (*App, *Hook, RunConfig, error) {
	a, err := p.reload()
	if err != nil {
		return p.a, nil, RunConfig{}, err
	}
	x, err := a.FindAny(name)
	if err != nil {
		return a, nil, RunConfig{}, err
	}
	c, err := a.RunConfig(x)
	return a, x, c, err
}

func paused(a *App, x *Hook, c RunConfig, occ occurrence.Actual) string {
	if t := occ.Trigger(); t != occurrence.Scheduled && t != occurrence.OnEvent {
		return ""
	}
	if !c.Enabled {
		return "it's paused"
	}
	if t := x.trigger.approval(); t != nil {
		if w, err := a.FindStream(t.Stream); err == nil {
			if on, err := a.Enabled(StreamItem(w)); err == nil && !on {
				return "its stream " + t.Stream + " is paused"
			}
		}
	}
	return ""
}

func (p *pipeline) run(ctx context.Context, d dispatch.Due) {
	name := d.Hook()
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
		p.disp.Drop(name)
		logf("%s: dropped %s and what waited after it: %s", name, d.Occurrence.ID(), why)
		return
	}
	if ctx.Err() != nil {
		logf("%s: not run %s: the scheduler stopped before its turn", name, forText(d.Occurrence))
		recordMissed(a, x, d.Occurrence, droppedRun("not run: the scheduler stopped before its turn"))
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
	logf("%s: running %s", name, forText(occ))
	res, err := a.Run(ctx, x, RunOptions{Occurrence: occ, QueuedAt: d.QueuedAt, StaleAfter: occ.At().Add(c.Staleness), Log: logWriter{name}})
	switch {
	case errors.Is(err, ErrStopped):
		p.disp.Drop(name)
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, res.Line)
	}
}

func (p *pipeline) admit(a *App, x *Hook, c RunConfig, occ occurrence.Actual) (occurrence.Actual, bool) {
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
		p.pause(a, x, fresh, n, c.Rate, "; its action may be setting it off again (a loop)")
		return fresh, false
	}
	return fresh, true
}

func (p *pipeline) overflowed(a *App, x *Hook, c RunConfig, occ occurrence.Actual) {
	if !x.trigger.rateLimited() {
		return
	}
	if adm, n := p.limit.Admit(x.Name(), c.Rate, time.Now()); adm == dispatch.Pause {
		p.pause(a, x, occ, n, c.Rate, "")
	}
}

func forText(occ occurrence.Actual) string {
	if occ.Clocked() {
		return "(due " + occ.At().Format("Mon 15:04") + ")"
	}
	return "for " + occ.ID()
}

func (p *pipeline) pause(a *App, x *Hook, occ occurrence.Actual, n, rate int, why string) {
	name := x.Name()
	why = fmt.Sprintf("paused: it was due to run %d times in the last hour, more than %d times its rate "+
		"(%d an hour)%s. Resume it with `%s %s resume %s`", n, LoopFactor, rate, why, product.Command, x.Store().Group, name)
	logf("%s: %s", name, why)
	if err := a.SetEnabled(x, false); err != nil {
		logf("%s: couldn't pause it: %v", name, err)
	}
	p.disp.Drop(name)
	p.mu.Lock()
	for w, ls := range p.listening {
		p.listening[w] = slices.DeleteFunc(slices.Clone(ls), func(l listener) bool { return l.x.Name() == name })
	}
	p.mu.Unlock()
	if p.wake != nil {
		p.wake()
	}
	now := time.Now()
	recordRun(a, x, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why}, nil)
}

func (p *pipeline) missed(d dispatch.Due, late time.Duration) {
	name, occ := d.Hook(), d.Occurrence
	a, x, c, err := p.hook(name)
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID(), dispatch.MaxPending)
		if err == nil {
			recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
			p.overflowed(a, x, c, occ)
		}
		return
	}
	log, reason := missedText(occ, late)
	logf("%s: %s", name, log)
	recordMissed(a, x, occ, runstatus.Run{StartedAt: occ.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
}

func missedText(occ occurrence.Actual, late time.Duration) (log, reason string) {
	if occ.Clocked() {
		due := occ.At().Format("Mon 15:04")
		return fmt.Sprintf("missed its %s occurrence (%s late)", due, late.Round(time.Minute)),
			fmt.Sprintf("not run at %s (computer asleep or off?); %s late is past the staleness window", due, late.Round(time.Minute))
	}
	return fmt.Sprintf("missed %s (%s late)", occ.ID(), late.Round(time.Second)),
		fmt.Sprintf("not run: it waited for its turn until %s late, past its staleness", late.Round(time.Second))
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func recordMissed(a *App, x *Hook, occ occurrence.Actual, run runstatus.Run) {
	if done, err := history.Recorded(a.Layout.History(), occ.Hook(), occ.Key(), occ.At().Add(-history.Day)); err != nil || done {
		return
	}
	recordRun(a, x, occ, run, nil)
}

func (p *pipeline) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
		return
	}
	s, _ := p.a.subjectFor(nil, d.Hook())
	logf("%s: queued behind another run %s", d.Hook(), forText(d.Occurrence))
	writeStatus(p.a, s, forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
}

func (p *pipeline) stop() {
	p.runner.Stop()
	p.disp.Wait()
}
