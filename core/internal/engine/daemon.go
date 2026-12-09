package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

// Daemon timings.
const (
	// TickInterval is how often the daemon checks for due routines; a
	// change to what it runs makes a pass at once (see wake.go).
	TickInterval = 30 * time.Second
	// HeartbeatInterval is how often the daemon confirms it's alive in run status.
	HeartbeatInterval = 10 * time.Second
	// HeartbeatTTL is how long one heartbeat holds. If the daemon stops (crash,
	// not running) the status expires, which frontends report as not responding.
	HeartbeatTTL = time.Minute
	// GapsRefresh is how often the daemon works out gaps nothing recorded
	// has changed: occurrences that passed without a run. A run, a dropped
	// event, a dismissal or a backfill records them at once; a change to a
	// routine's config or to when it's on, at the next pass.
	GapsRefresh = 5 * time.Minute
	// WakeSettle is how long the daemon gives the network to come back after
	// the computer wakes, before starting runs.
	WakeSettle = 15 * time.Second
	// awakePoll is how often a run waiting for the computer to wake fully
	// (not a maintenance wake) checks again.
	awakePoll = 15 * time.Second
)

// The daemon's work outside the app's files when it starts (variables for
// tests, which never run the login shell or read the plan's usage).
var (
	saveLoginPath = sysenv.SaveLoginShellPath
	refreshUsage  = func(ctx context.Context, a *App) error { _, err := a.Usage(ctx, time.Now()); return err }
)

// Daemon runs routines on their schedules until ctx ends, re-reading config,
// settings and routine files on every pass: every TickInterval, and at once
// when woken (Wake). Only one runs at a time (a lock).
func (a *App) Daemon(ctx context.Context) error {
	unlock, err := filelock.Lock(a.Layout.DaemonLock(), false)
	if err != nil {
		return errors.New("another " + product.Command + " daemon is already running")
	}
	defer unlock()
	logf("daemon started (config %s)", a.Layout.Config())
	a.recordInterrupted()
	go heartbeat(ctx, a.Layout.RunStatus())
	a.prepare(ctx)

	reload := func() (b *App, err error) {
		if b, err = Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets); err == nil {
			b.Plugins.Apps = a.Plugins.Apps
		}
		return b, err
	}
	ev := newEvents(a, reload)
	wake := newWaker()
	ev.wake = wake.poke
	_ = os.Remove(a.Layout.WakeRequest())
	go watchWake(ctx, a.Layout.WakeRequest(), wake)
	recordAgentProblem(a.Layout)
	remotes := newRemoteKeeper(a.Layout)
	s := &scheduler.Scheduler{StatePath: a.Layout.SchedulerState(), Jobs: passer(ctx, reload, ev, remotes), Dispatcher: ev.disp}
	go stopWaiting(ctx, a, ev.disp)
	go servePermissionRequests(ctx, a, ev, reload, newFollower(wake))

	lastPrune, lastTick := time.Time{}, time.Now()
	updates := newAutoUpdater()
	for {
		if slept := sysenv.SleptSince(lastTick); slept >= sysenv.SleepGap {
			logf("the computer woke up (asleep %s)", slept.Round(time.Minute))
			sleepCtx(ctx, WakeSettle)
		}
		lastTick = time.Now()
		a.tick(ctx, s)
		if time.Since(lastPrune) > time.Hour {
			if cur, err := reload(); err == nil {
				pruneHistory(cur)
			}
			lastPrune = time.Now()
		}
		if ctx.Err() == nil {
			updates.pass(ctx, a, time.Now())
		}
		select {
		case <-ctx.Done():
			shutdown(ev, remotes)
			return nil
		case <-time.After(TickInterval):
		case <-wake.c:
		}
	}
}

func (a *App) recordInterrupted() {
	marked, err := runstatus.MarkInterrupted(a.Layout.RunStatus(), time.Now())
	if err != nil {
		logf("run status: %v", err)
	}
	for name, run := range marked {
		logf("%s: %s", name, run.Reason)
		occ := occurrence.Occurrence{Trigger: cmp.Or(run.Trigger, occurrence.Schedule)}
		if run.For != nil {
			occ.At = *run.For
		}
		s, _ := a.subjectFor(nil, name)
		saveRun(a, s, occ, run, nil, true)
		afterRecord(a, name, nil, nil)
	}
}

func (a *App) prepare(ctx context.Context) {
	if err := a.migrateNamespace(); err != nil {
		logf("routine and hook files: %v", err)
	}
	if err := a.RecordMatchedInstalls(); err != nil {
		logf("templates: matching installs to their templates: %v", err)
	}
	pathStart := time.Now()
	if err := saveLoginPath(a.Layout.LoginPath()); err != nil {
		logf("login shell PATH: %v (keeping %s)", err, os.Getenv("PATH"))
	} else {
		logf("login shell PATH added (%s)", time.Since(pathStart).Round(100*time.Millisecond))
	}
	go func() {
		if err := refreshUsage(ctx, a); err != nil {
			logf("usage: %v", err)
		}
	}()
}

func passer(ctx context.Context, reload func() (*App, error), ev *events, remotes *remoteKeeper) func() ([]scheduler.Job, error) {
	setup, apps, checked := &setupNotifier{}, &appKeeper{}, gapChecks{}
	return func() ([]scheduler.Job, error) {
		cur, err := reload()
		if err != nil {
			return nil, err
		}
		recordPermissions(cur, ev, time.Now())
		now := time.Now()
		p, err := cur.plan(checked, now)
		if err != nil {
			return nil, err
		}
		if err := runstatus.Sync(cur.Layout.RunStatus(), p.setups, now); err != nil {
			logf("run status: %v", err)
		}
		apps.keep(ctx, cur, time.Now())
		recordSetup(cur, setup)
		ev.sync(ctx, cur, p.listening)
		remotes.sync(ctx, cur.Config.Remotes)
		return p.jobs, nil
	}
}

func (a *App) tick(ctx context.Context, s *scheduler.Scheduler) {
	problem := ""
	if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
		logf("scheduler: %v", err)
		problem = err.Error()
	}
	if err := runstatus.SetProblem(a.Layout.RunStatus(), problem, time.Now()); err != nil {
		logf("run status: %v", err)
	}
	if err := syncWaiting(a.Layout, time.Now()); err != nil {
		logf("run status: notifications waiting: %v", err)
	}
	notifyTurnedRed(a, time.Now())
}

func shutdown(ev *events, remotes *remoteKeeper) {
	done := make(chan struct{})
	go func() { ev.stop(); remotes.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		logf("runs still going after 30s; they'll be marked interrupted on the next start")
	}
	logf("daemon stopped")
}

// untilFullyAwake waits until the computer is awake for work before a
// scheduled run starts: a Mac in a maintenance wake ("dark wake") sleeps again
// within seconds, cutting the run off. Once it has waited, it gives the network
// WakeSettle to come back. The run's staleness is checked after this, so a
// long wait makes it missed. False when ctx ended first.
func untilFullyAwake(ctx context.Context, name string) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	for !sysenv.FullyAwake() {
		if !sleepCtx(ctx, awakePoll) {
			return false
		}
	}
	return sleepCtx(ctx, WakeSettle)
}

// sleepCtx waits for d, or until ctx ends (false).
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// heartbeat keeps the run status valid while the daemon is alive. It also
// re-evaluates health over time (e.g. an occurrence that isn't picked up makes it "error").
func heartbeat(ctx context.Context, path string) {
	t := time.NewTicker(HeartbeatInterval)
	defer t.Stop()
	for {
		if err := runstatus.Heartbeat(path, time.Now(), HeartbeatTTL); err != nil {
			logf("heartbeat: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SyncStatus records each routine's state in run status (paused or not, its
// next run, why it can't be scheduled), as the scheduler does on each pass:
// after a command changes a routine, frontends see it at once, not up to a
// pass later. Until the scheduler has first recorded what's trusted, it's
// left to the scheduler. The notifications waiting to be acknowledged are
// recorded either way.
func (a *App) SyncStatus(now time.Time) error {
	waitErr := syncWaiting(a.Layout, now)
	if _, initialized, err := a.TrustStore().Load(); err != nil || !initialized {
		return errors.Join(waitErr, err)
	}
	p, err := a.plan(nil, now)
	if err != nil {
		return err
	}
	return errors.Join(waitErr, runstatus.Sync(a.Layout.RunStatus(), p.setups, now))
}

type pass struct {
	jobs      []scheduler.Job
	listening map[string][]listener
	setups    map[string]runstatus.Setup
	now       time.Time
}

func (a *App) plan(checked gapChecks, now time.Time) (*pass, error) {
	if err := a.InitTrust(); err != nil {
		return nil, err
	}
	p := &pass{listening: map[string][]listener{}, setups: map[string]runstatus.Setup{}, now: now}
	for _, g := range runGroups {
		items, broken, err := a.group(g)
		if err != nil {
			return nil, err
		}
		for _, b := range broken {
			p.setups[b.Name] = runstatus.Setup{Hook: g == GroupHooks, Enabled: true, Problem: b.Err.Error()}
		}
		for _, x := range as[*Hook](items) {
			rd := a.Assess(x)
			x.plan(p, a, rd)
			if s, ok := p.setups[x.Name()]; ok {
				p.setups[x.Name()] = a.withGaps(x, rd, s, checked, now)
			}
		}
	}
	return p, nil
}

type gapChecks map[string]gapCheck

type gapCheck struct {
	c  RunConfig
	on string
	at time.Time
}

func (a *App) withGaps(x *Hook, rd Readiness, s runstatus.Setup, checked gapChecks, now time.Time) runstatus.Setup {
	name := x.Name()
	s.KeepGaps, s.CatchingUp = true, a.CatchingUp(name)
	if rd.ConfigErr != nil || checked == nil {
		return s
	}
	on, _, _ := scheduler.LoadOn(a.Layout.SchedulerState(), name)
	was, seen := checked[name]
	cur := gapCheck{c: rd.Config, on: fmt.Sprint(on), at: now}
	if seen && was.c == cur.c && was.on == cur.on && now.Sub(was.at) < GapsRefresh {
		return s
	}
	if gaps, err := a.gapsOf(x, rd.Config, nil, now); err == nil {
		s.Gaps, s.OldestGap = runstatus.GapsOf(gaps)
		s.KeepGaps = false
		checked[name] = cur
	}
	return s
}

// pruneHistory deletes history entries older than history.retention-days,
// and the notifications the notifications.* settings don't keep.
func pruneHistory(a *App) {
	if err := notifications.Prune(a.Layout.Notifications(), notificationKeep(a.Layout), time.Now()); err != nil {
		logf("notifications: %v", err)
	}
	vals, err := a.Settings()
	if err != nil {
		logf("history: %v", err)
		return
	}
	days := vals.Int("history.retention-days")
	if err := history.Prune(a.Layout.History(), time.Now().AddDate(0, 0, -days)); err != nil {
		logf("history: %v", err)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// logWriter prefixes a routine's progress lines (tool calls) in the daemon log.
type logWriter struct{ routine string }

func (w logWriter) Write(p []byte) (int, error) {
	logf("%s: %s", w.routine, string(trimNL(p)))
	return len(p), nil
}

func trimNL(p []byte) []byte {
	for len(p) > 0 && p[len(p)-1] == '\n' {
		p = p[:len(p)-1]
	}
	return p
}

// stopWaiting stops runs still waiting in the dispatcher's queue when a
// stop request for them comes in (runs already handed over watch for it
// themselves): they're taken out of the queue and recorded as stopped.
func stopWaiting(ctx context.Context, a *App, d *dispatch.Dispatcher) {
	t := time.NewTicker(stopPoll)
	defer t.Stop()
	dir := a.Layout.StopRequests()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // no requests yet
		}
		for _, e := range entries {
			name := e.Name()
			due, ok := d.Drop(name)
			if !ok {
				continue
			}
			occ, queuedAt := due.Occurrence, due.QueuedAt
			_ = os.Remove(filepath.Join(dir, name))
			logf("%s: stopped while waiting for its turn", name)
			now := time.Now()
			recordRun(a, nil, name, occ, runstatus.Run{
				StartedAt: now, FinishedAt: &now, QueuedAt: queuedAt,
				Outcome: runstatus.OutcomeStopped, Reason: "stopped on request (" + product.Command + " stop) while waiting for its turn",
			}, nil)
		}
	}
}

// recordSetup puts the setup steps still to do in run status, so unfinished
// setup shows (red, with what's left) without frontends asking, and tells me
// with a notification when there's a step it hasn't told me about.
func recordSetup(a *App, n *setupNotifier) {
	left, err := a.SetupLeft()
	if err != nil {
		logf("setup: %v", err)
		return
	}
	now := time.Now()
	if err := runstatus.SetSetup(a.Layout.RunStatus(), left, now); err != nil {
		logf("run status: %v", err)
	}
	n.record(a, left, now)
}
