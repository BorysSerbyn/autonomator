package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// LoopFactor times a hook's rate in an hour pauses it.
const LoopFactor = 3

const rateWindow = time.Hour

type events struct {
	a         *App
	reload    func() (*App, error)
	disp      *dispatch.Dispatcher
	runner    *watchers.Runner
	limit     *dispatch.Limiter
	wake      func()
	mu        sync.Mutex
	listening map[string][]listener
}

type listener struct {
	x *Hook
	t *on
	c RunConfig
}

func newEvents(a *App, reload func() (*App, error)) *events {
	e := &events{a: a, reload: reload, listening: map[string][]listener{}, limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor}}
	e.runner = &watchers.Runner{StatePath: a.Layout.WatcherState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: e.heard}
	e.runner.Load()
	e.disp = &dispatch.Dispatcher{Run: e.run, Missed: e.missed, Queued: e.queued}
	return e
}

func (e *events) sync(ctx context.Context, a *App, listening map[string][]listener) {
	ws, _, err := a.Watchers()
	if err != nil {
		logf("watchers: %v", err)
		return
	}
	var want []watchers.Run
	for _, w := range ws {
		x := WatcherItem(w)
		if len(listening[w.Name]) == 0 {
			continue
		}
		if enabled, err := a.Enabled(x); err != nil || !enabled {
			continue
		}
		if r, err := a.Review(x); err == nil && r.Trusted && !blocked(a.Permissions(x)) {
			b, _ := json.Marshal(r.Approval)
			want = append(want, watchers.Run{Watcher: w, Key: string(b) + w.Mode, Invoke: func() (programs.Invocation, error) {
				inv, err := a.watcherInvocation(w)
				inv.Log = logWriter{"watcher " + w.Name}
				return inv, err
			}})
		}
	}
	e.mu.Lock()
	e.listening = listening
	e.mu.Unlock()
	e.runner.Sync(ctx, want)
}

func (e *events) heard(ctx context.Context, watcher string, evs []watchers.Event, now time.Time) {
	e.mu.Lock()
	targets := e.listening[watcher]
	e.mu.Unlock()
	for _, ev := range evs {
		for _, l := range targets {
			if l.t.h.On.Matches(ev.Type) {
				e.offer(ctx, l, ev, now)
			}
		}
	}
}

func (e *events) offer(ctx context.Context, l listener, ev watchers.Event, now time.Time) {
	name := l.x.Name()
	if late, stale := occurrence.Stale(ev.At, now, l.c.Staleness); stale {
		why := fmt.Sprintf("it happened %s ago, past its staleness (%s)", late.Round(time.Second), settings.DurationText(l.c.Staleness))
		logf("%s: dropped %s event %s: %s", name, ev.Type, ev.ID, why)
		if l.c.StandsAlone {
			recordMissed(e.a, l.x, name, hooks.Occurrence(occurrence.Event, ev), droppedRun("not run: "+why))
		}
		return
	}
	e.disp.Submit(ctx, l.t.due(l.c, ev))
}

func (e *events) hook(name string) (*App, *Hook, RunConfig, error) {
	a, err := e.reload()
	if err != nil {
		return e.a, nil, RunConfig{}, err
	}
	x, err := a.FindAny(name)
	if err != nil {
		return a, nil, RunConfig{}, err
	}
	c, err := a.RunConfig(x)
	return a, x, c, err
}

func (e *events) run(ctx context.Context, d dispatch.Due) {
	name := d.Target
	a, x, c, err := e.hook(name)
	fail := func(err error) {
		logf("%s: %v", name, err)
		if _, ok := a.subjectFor(x, name); !ok {
			return
		}
		run := runOutcome(d.Occurrence.At, time.Now(), nil, err)
		run.QueuedAt = d.QueuedAt
		recordRun(a, x, name, d.Occurrence, run, nil)
	}
	if err != nil {
		fail(err)
		return
	}
	occ, ok := x.admit(e, a, c, d)
	if !ok {
		return
	}
	if !untilFullyAwake(ctx, name) {
		fail(errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)"))
		return
	}
	logf("%s: running %s", name, forText(occ))
	res, err := a.Run(ctx, x, RunOptions{Occurrence: occ, QueuedAt: d.QueuedAt, StaleAfter: occ.At.Add(c.Staleness), Log: logWriter{name}})
	switch {
	case errors.Is(err, ErrStopped):
		e.disp.Drop(name)
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, res.Line)
	}
}

func forText(occ occurrence.Occurrence) string {
	if occ.Trigger == occurrence.Schedule {
		return "(due " + occ.At.Format("Mon 15:04") + ")"
	}
	return "for " + occ.ID
}

func (e *events) pause(a *App, x *Hook, occ occurrence.Occurrence, n, rate int, why string) {
	name := x.Name()
	why = fmt.Sprintf("paused: it was due to run %d times in the last hour, more than %d times its rate "+
		"(%d an hour)%s. Resume it with `%s hooks resume %s`", n, LoopFactor, rate, why, product.Command, name)
	logf("%s: %s", name, why)
	if err := a.SetEnabled(x, false); err != nil {
		logf("%s: couldn't pause it: %v", name, err)
	}
	e.disp.Drop(name)
	e.mu.Lock()
	for w, ls := range e.listening {
		e.listening[w] = slices.DeleteFunc(ls, func(l listener) bool { return l.x.Name() == name })
	}
	e.mu.Unlock()
	if e.wake != nil {
		e.wake()
	}
	now := time.Now()
	recordRun(a, x, name, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why}, nil)
}

func (e *events) missed(d dispatch.Due, late time.Duration) {
	name, occ := d.Target, d.Occurrence
	a, x, c, err := e.hook(name)
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID, dispatch.MaxPending)
		if err == nil {
			recordMissed(a, x, name, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
			x.overflowed(e, a, c, occ)
		}
		return
	}
	reason := fmt.Sprintf("not run: it waited for its turn until %s late, past its staleness", late.Round(time.Second))
	if occ.Trigger == occurrence.Schedule {
		logf("%s: missed its %s occurrence (%s late)", name, occ.At.Format("Mon 15:04"), late.Round(time.Minute))
		reason = fmt.Sprintf("not run at %s (computer asleep or off?); %s late is past the staleness window",
			occ.At.Format("Mon 15:04"), late.Round(time.Minute))
	} else {
		logf("%s: missed %s (%s late)", name, occ.ID, late.Round(time.Second))
	}
	recordMissed(a, x, name, occ, runstatus.Run{StartedAt: occ.At, Outcome: runstatus.OutcomeMissed, Reason: reason})
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func recordMissed(a *App, x *Hook, name string, occ occurrence.Occurrence, run runstatus.Run) {
	if done, err := history.Recorded(a.Layout.History(), name, occurrenceOf(occ), occ.At.Add(-history.Day)); err != nil || done {
		return
	}
	recordRun(a, x, name, occ, run, nil)
}

func (e *events) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
		return
	}
	s, _ := e.a.subjectFor(nil, d.Target)
	logf("%s: queued behind another run %s", d.Target, forText(d.Occurrence))
	writeStatus(e.a, s, forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
}

func (e *events) stop() {
	e.runner.Stop()
	e.disp.Wait()
}
