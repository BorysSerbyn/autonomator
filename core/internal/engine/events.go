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

// The daemon's runs come from two sources, both through one dispatcher: the
// clock (the scheduler, whose routines and programs are due on their
// schedules) and the watchers hooks listen to (watchers.Runner, which keeps
// each one's cursor and the events it has seen in watcher-state.json; each
// new event goes to the hooks listening for it). The dispatcher runs each
// one in turn (one run of each at a time; LLM ones take turns in the run
// queue, programs don't).
//
//   - An event older than a hook's staleness is dropped, when it comes and
//     again before the run starts (one that waited out a sleep).
//   - A hook starts at most its rate of runs in any hour; past it, the event
//     is dropped. One due to run more than LoopFactor times its rate in an
//     hour is paused, with a run recorded as skipped saying why.
//   - Every occurrence taken on that isn't run is recorded as missed, once.

// Event limits.
const (
	// LoopFactor times a hook's rate in an hour pauses it.
	LoopFactor = 3
	// rateWindow is the window rates are counted in.
	rateWindow = time.Hour
)

// events is the daemon's dispatching: the watchers' side, and the runs of
// both sources.
type events struct {
	// a is the app the daemon started with: what records a run when it
	// can't be loaded again.
	a      *App
	reload func() (*App, error)
	disp   *dispatch.Dispatcher
	runner *watchers.Runner
	limit  *dispatch.Limiter
	// wake asks the daemon for a pass now (nil: none), after a change made
	// here: a hook paused for its rate stops its watcher at once.
	wake func()

	mu        sync.Mutex
	listening map[string][]listener // by watcher
}

// listener is a hook that's on, listening to a watcher.
type listener struct {
	t         *on
	staleness time.Duration
	parallel  bool
}

func newEvents(a *App, reload func() (*App, error)) *events {
	e := &events{a: a, reload: reload, listening: map[string][]listener{}, limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor}}
	e.runner = &watchers.Runner{StatePath: a.Layout.WatcherState(), Awake: sysenv.FullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: e.heard}
	e.runner.Load()
	e.disp = &dispatch.Dispatcher{Run: e.run, Missed: e.missed, Queued: e.queued}
	return e
}

// sync runs the watchers that hooks that are on listen to (trusted, not
// paused, every permission they declare granted) and stops the others, on
// every pass of the daemon (one comes at once after a change: see wake.go),
// so changes apply without a restart.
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
		if r, err := a.Review(x); err == nil && r.Trusted && !blocked(a.Permissions(x)) { // else the hooks listening say why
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

// heard offers the new events a watcher printed to the hooks listening for
// them.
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

// offer hands an event to a hook, unless it's past the hook's staleness:
// then it isn't taken on, and is recorded only when the hook's runs stand
// alone (a gap to catch up).
func (e *events) offer(ctx context.Context, l listener, ev watchers.Event, now time.Time) {
	name := l.t.h.Name
	if late, stale := occurrence.Stale(ev.At, now, l.staleness); stale {
		logf("%s: dropped %s event %s: it happened %s ago, past its staleness (%s)", name, ev.Type, ev.ID,
			late.Round(time.Second), settings.DurationText(l.staleness))
		if a, x, c, err := e.hook(name); err == nil && c.StandsAlone {
			recordMissed(a, x, name, hooks.Occurrence(occurrence.Event, ev), droppedRun(fmt.Sprintf("not run: it happened %s ago, past its staleness (%s)",
				late.Round(time.Second), settings.DurationText(l.staleness))))
		}
		return
	}
	e.disp.Submit(ctx, l.t.due(l, ev))
}

// hook is the routine, program or hook named name as it is now (the app
// reloaded), with its config.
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

// run runs what the dispatcher hands over. Anything that stops it from
// running is recorded as a failed run, not just logged: its occurrence is
// already handled.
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
	occ, ok := x.Trigger.admit(e, a, x, c, d)
	if !ok {
		return
	}
	if !untilFullyAwake(ctx, name) {
		fail(errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)"))
		return
	}
	logf("%s: running for %s", name, occ.ID)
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

// pause pauses a hook that ran far past its rate, recording why as a
// skipped run (so its health says so, and a notification tells me).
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
		e.listening[w] = slices.DeleteFunc(ls, func(l listener) bool { return l.t.h.Name == name })
	}
	e.mu.Unlock()
	if e.wake != nil {
		e.wake()
	}
	now := time.Now()
	recordRun(a, x, name, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why}, nil)
}

// missed records an occurrence that went stale before it could run (too
// late when it was due, or waiting behind other runs), or that found too
// many runs of it waiting already.
func (e *events) missed(d dispatch.Due, late time.Duration) {
	name, occ := d.Target, d.Occurrence
	a, x, c, err := e.hook(name)
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID, dispatch.MaxPending)
		if err == nil {
			recordMissed(a, x, name, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
			x.Trigger.overflowed(e, a, x, c, occ)
		}
		return
	}
	logf("%s: missed %s (%s late)", name, occ.ID, late.Round(time.Second))
	var t Trigger = clock{}
	switch {
	case x != nil:
		t = x.Trigger
	case len(hooks.EventsOf(occ)) > 0:
		t = &on{}
	}
	recordMissed(a, x, name, occ, runstatus.Run{StartedAt: occ.At, Outcome: runstatus.OutcomeMissed, Reason: t.missed(occ, late)})
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

// recordMissed records an occurrence taken on that wasn't run, whatever
// its trigger and however its runs follow each other, once: an event
// printed again after its watcher forgot it isn't missed twice.
func recordMissed(a *App, x *Hook, name string, occ occurrence.Occurrence, run runstatus.Run) {
	if done, err := history.Recorded(a.Layout.History(), name, occurrenceOf(occ), occ.At.Add(-history.Day)); err != nil || done {
		return
	}
	recordRun(a, x, name, occ, run, nil)
}

// queued records a run waiting in the queue behind another run.
func (e *events) queued(d dispatch.Due) {
	if d.QueuedAt == nil {
		return
	}
	s, _ := e.a.subjectFor(nil, d.Target)
	logf("%s: queued behind another run (for %s)", d.Target, d.Occurrence.ID)
	writeStatus(e.a, s, forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
}

// stop stops the watchers and waits for them and the hooks' runs.
func (e *events) stop() {
	e.runner.Stop()
	e.disp.Wait()
}
