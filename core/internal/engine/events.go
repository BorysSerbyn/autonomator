package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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

// The daemon runs hooks beside the scheduler, in the same process: it runs
// the watchers hooks listen to (watchers.Runner, which keeps each one's
// cursor and the events it has seen in watcher-state.json), and hands each
// new event to the hooks listening for it through the dispatcher, which runs
// them as the scheduler runs routines (one run of a hook at a time; LLM ones
// take turns in the run queue, programs don't).
//
//   - An event older than a hook's staleness is dropped, when it comes and
//     again before the run starts (one that waited out a sleep).
//   - A hook starts at most its rate of runs in any hour; past it, the event
//     is dropped. One due to run more than LoopFactor times its rate in an
//     hour is paused, with a run recorded as skipped saying why.

// Event limits.
const (
	// LoopFactor times a hook's rate in an hour pauses it.
	LoopFactor = 3
	// rateWindow is the window rates are counted in.
	rateWindow = time.Hour
)

// fullyAwake is sysenv.FullyAwake (a variable for tests).
var fullyAwake = sysenv.FullyAwake

// events is the daemon's event side.
type events struct {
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
	name      string
	on        hooks.On
	staleness time.Duration
	parallel  bool
	batch     bool
}

func newEvents(a *App, reload func() (*App, error)) *events {
	e := &events{reload: reload, listening: map[string][]listener{}, limit: &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor}}
	e.runner = &watchers.Runner{StatePath: a.Layout.WatcherState(), Awake: fullyAwake, Slept: sysenv.Slept,
		Settle: WakeSettle, AwakePoll: awakePoll, MinBackoff: time.Second, Log: logf, Heard: e.heard}
	e.runner.Load()
	e.disp = &dispatch.Dispatcher{Run: e.run, Missed: e.missed, Queued: e.queued}
	return e
}

// sync runs the watchers that hooks that are on listen to (trusted, not
// paused, every permission they declare granted) and stops the others, on
// every pass of the daemon (one comes at once after a change: see wake.go),
// so changes apply without a restart.
func (e *events) sync(ctx context.Context, a *App) {
	all, _, err := a.Hooks()
	if err != nil {
		logf("hooks: %v", err)
		return
	}
	listening := map[string][]listener{}
	for _, x := range all {
		if l, ok := listenerOf(a, x); ok {
			listening[l.on.Watcher] = append(listening[l.on.Watcher], l)
		}
	}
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

// listenerOf is x as a listener, when it's a hook that's on: enabled, trusted, and
// with nothing keeping it from running but (maybe) its watcher failing (a
// permission its action needs that isn't granted keeps it too).
func listenerOf(a *App, x Runnable) (listener, bool) {
	h := x.(*hook)
	c, err := a.HookConfig(x)
	if err != nil || !c.Enabled {
		return listener{}, false
	}
	if why, err := a.Untrusted(x); err != nil || why != "" {
		return listener{}, false
	}
	if len(h.action.problems(a)) > 0 || len(a.listening(h.h, false)) > 0 || blocked(a.merged(h.action.needs(a))) {
		return listener{}, false
	}
	return listener{name: x.Name(), on: c.On, staleness: c.Staleness, parallel: !c.Queued, batch: c.Batch}, true
}

// heard offers the new events a watcher printed to the hooks listening for
// them.
func (e *events) heard(ctx context.Context, watcher string, evs []watchers.Event, now time.Time) {
	e.mu.Lock()
	targets := e.listening[watcher]
	e.mu.Unlock()
	for _, ev := range evs {
		for _, t := range targets {
			if t.on.Matches(ev.Type) {
				e.offer(ctx, t, ev, now)
			}
		}
	}
}

// offer hands an event to a hook, unless it's past the hook's staleness.
func (e *events) offer(ctx context.Context, l listener, ev watchers.Event, now time.Time) {
	if late, stale := occurrence.Stale(ev.At, now, l.staleness); stale {
		logf("%s: dropped %s event %s: it happened %s ago, past its staleness (%s)", l.name, ev.Type, ev.ID,
			late.Round(time.Second), settings.DurationText(l.staleness))
		if a, _, c, err := e.hook(l.name); err == nil {
			recordDropped(a, c, l.name, hooks.Occurrence(occurrence.Event, ev), fmt.Sprintf("not run: it happened %s ago, past its staleness (%s)",
				late.Round(time.Second), settings.DurationText(l.staleness)))
		}
		return
	}
	due := dispatch.Due{Target: l.name, Occurrence: hooks.Occurrence(occurrence.Event, ev), Staleness: l.staleness, Parallel: l.parallel}
	if l.batch {
		due.Merge = hooks.Merge
	}
	e.disp.Submit(ctx, due)
}

// hook is the hook named name as it is now (the app reloaded), with its
// config.
func (e *events) hook(name string) (*App, Runnable, HookConfig, error) {
	a, err := e.reload()
	if err != nil {
		return nil, nil, HookConfig{}, err
	}
	x, err := a.FindHook(name)
	if err != nil {
		return a, nil, HookConfig{}, err
	}
	c, err := a.HookConfig(x)
	return a, x, c, err
}

// run runs a hook for an occurrence the dispatcher hands over.
func (e *events) run(ctx context.Context, d dispatch.Due) {
	name := d.Target
	a, x, c, err := e.hook(name)
	if err != nil {
		logf("%s: %v", name, err)
		return
	}
	fresh, stale := hooks.Split(d.Occurrence, c.Staleness, time.Now())
	if len(stale) > 0 {
		recordDropped(a, c, name, hooks.Occurrence(d.Occurrence.Trigger, stale...), "not run: it went stale waiting for its turn")
	}
	if len(fresh) == 0 {
		logf("%s: dropped %s: it went stale waiting for its turn", name, d.Occurrence.ID)
		return
	}
	occ := hooks.Occurrence(d.Occurrence.Trigger, fresh...)
	switch adm, n := e.limit.Admit(name, c.Rate, time.Now()); adm {
	case dispatch.OverRate:
		logf("%s: dropped %s: it already ran %d times in the last hour (its rate)", name, occ.ID, c.Rate)
		recordDropped(a, c, name, occ, fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate))
		return
	case dispatch.Pause:
		e.pause(a, x, occ, fmt.Sprintf("paused: it was due to run %d times in the last hour, more than %d times its rate "+
			"(%d an hour); its action may be setting it off again (a loop). Resume it with `%s hooks resume %s`",
			n, LoopFactor, c.Rate, product.Command, name))
		return
	}
	if !untilFullyAwake(ctx, name) {
		run := runOutcome(time.Now(), time.Now(), nil, errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)"))
		recordRun(a, name, occ, run, nil)
		return
	}
	logf("%s: running for %s", name, occ.ID)
	res, err := a.Run(ctx, x, RunOptions{Occurrence: occ, QueuedAt: d.QueuedAt, StaleAfter: occ.At.Add(c.Staleness), Log: logWriter{name}})
	switch {
	case errors.Is(err, ErrStopped):
		e.disp.Drop(name) // stopping a hook's run drops what waited behind it
		logf("%s: stopped", name)
	case err != nil:
		logf("%s: failed: %v", name, err)
	default:
		logf("%s: done [%s]", name, res.Line)
	}
}

// pause pauses a hook that ran far past its rate, recording why as a
// skipped run (so its health says so, and a notification tells me).
func (e *events) pause(a *App, x Runnable, occ occurrence.Occurrence, why string) {
	name := x.Name()
	logf("%s: %s", name, why)
	if err := a.SetEnabled(x, false); err != nil {
		logf("%s: couldn't pause it: %v", name, err)
	}
	e.disp.Drop(name)
	e.mu.Lock()
	for w, ls := range e.listening {
		e.listening[w] = slices.DeleteFunc(ls, func(l listener) bool { return l.name == name })
	}
	e.mu.Unlock()
	if e.wake != nil {
		e.wake()
	}
	now := time.Now()
	recordRun(a, name, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: why}, nil)
}

// missed is a hook's run that went stale waiting behind other runs, or found
// too many runs of it waiting already.
func (e *events) missed(d dispatch.Due, late time.Duration) {
	name := d.Target
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, d.Occurrence.ID, dispatch.MaxPending)
		if a, x, c, err := e.hook(name); err == nil {
			recordDropped(a, c, name, d.Occurrence, fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending))
			if adm, n := e.limit.Admit(name, c.Rate, time.Now()); adm == dispatch.Pause {
				e.pause(a, x, d.Occurrence, fmt.Sprintf("paused: it was due to run %d times in the last hour, more than %d times its rate "+
					"(%d an hour). Resume it with `%s hooks resume %s`", n, LoopFactor, c.Rate, product.Command, name))
			}
		}
		return
	}
	a, err := e.reload()
	if err != nil {
		return
	}
	logf("%s: missed %s (%s late)", name, d.Occurrence.ID, late.Round(time.Second))
	recordRun(a, name, d.Occurrence, runstatus.Run{
		StartedAt: d.Occurrence.At, Outcome: runstatus.OutcomeMissed,
		Reason: fmt.Sprintf("not run: it waited for its turn until %s late, past its staleness", late.Round(time.Second)),
	}, nil)
}

// recordDropped records a hook's events dropped unrun as a missed run, with
// them, when its runs stand alone (c is its config: they're a gap), unless
// their occurrence has a record already: an event printed again after its
// watcher forgot it (seen IDs don't last as long as the window) isn't
// missed again.
func recordDropped(a *App, c HookConfig, name string, occ occurrence.Occurrence, reason string) {
	if !c.StandsAlone {
		return
	}
	if done, err := history.Recorded(a.Layout.History(), name, occurrenceOf(occ), occ.At.Add(-history.Day)); err != nil || done {
		return
	}
	now := time.Now()
	saveRun(a, name, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}, nil, true)
	afterRecord(a, name, &c.RunConfig)
}

// queued records a hook's run waiting in the queue behind another run.
func (e *events) queued(d dispatch.Due) {
	a, err := e.reload()
	if err != nil || d.QueuedAt == nil {
		return
	}
	logf("%s: queued behind another run", d.Target)
	writeStatus(a, d.Target, forOccurrence(runstatus.Run{StartedAt: *d.QueuedAt, QueuedAt: d.QueuedAt, Outcome: runstatus.OutcomeQueued}, d.Occurrence))
}

// stop stops the watchers and waits for them and the hooks' runs.
func (e *events) stop() {
	e.runner.Stop()
	e.disp.Wait()
}

// hookSetups is how each hook is set up, for run status: enabled, the
// watcher it listens to, and why it can't run when it's on (its settings,
// its action's problems, its watcher missing, or it isn't trusted), with
// what's wrong with its watcher apart (failing, untrusted, paused, a
// permission it needs), said about the watcher: every hook on it says the
// same, and run status makes it one reason.
func hookSetups(a *App) map[string]runstatus.Setup {
	out := map[string]runstatus.Setup{}
	all, broken, err := a.Hooks()
	if err != nil {
		return out
	}
	for _, b := range broken {
		out[b.Name] = runstatus.Setup{Hook: true, Enabled: true, Problem: b.Err.Error()}
	}
	for _, x := range all {
		rd := a.Assess(x)
		h, _ := AsHook(x)
		setup := runstatus.Setup{Hook: true, Enabled: rd.Config.Enabled, Watcher: h.On.Watcher}
		switch {
		case rd.ConfigErr != nil:
			setup.Enabled, setup.Problem = true, rd.ConfigErr.Error()
		case rd.Config.Enabled:
			var own, watcher []string
			for _, p := range rd.All() {
				if about := p.AboutWatcher(); about != "" {
					watcher = append(watcher, about)
				} else {
					own = append(own, p.Text)
				}
			}
			setup.Problem, setup.WatcherProblem = strings.Join(own, "; "), strings.Join(watcher, "; ")
			setup.TurnOn = OnlyTrust(rd.All())
		}
		out[x.Name()] = setup
	}
	return out
}
