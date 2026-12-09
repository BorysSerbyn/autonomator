package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

	plugins := a.builtin
	reload := func() (b *App, err error) {
		if b, err = Load(a.Layout.Config(), plugins, a.Plugins.Secrets); err == nil {
			b.Plugins.Apps = a.Plugins.Apps
		}
		return b, err
	}
	logf("daemon started (config %s)", a.Layout.Config())
	statusPath := a.Layout.RunStatus()
	// Runs still marked running were cut off when the last daemon stopped.
	marked, err := runstatus.MarkInterrupted(statusPath, time.Now())
	if err != nil {
		logf("run status: %v", err)
	}
	for name, run := range marked {
		logf("%s: %s", name, run.Reason)
		occ := occurrence.Occurrence{Trigger: run.Trigger}
		if occ.Trigger == "" { // recorded before runs carried their trigger
			occ.Trigger = occurrence.Schedule
		}
		if run.For != nil {
			occ.At = *run.For
		}
		recordRun(a, name, occ, run, nil)
	}
	go heartbeat(ctx, statusPath)
	if err := a.migrateNamespace(); err != nil {
		logf("routine and hook files: %v", err)
	}
	// What was installed from templates before installs were recorded is
	// matched to its template once, so later templates compare with it.
	if err := a.RecordMatchedInstalls(); err != nil {
		logf("templates: matching installs to their templates: %v", err)
	}
	// Started by the OS with a minimal PATH: add the login shell's, so the
	// tools routines start (claude, MCP servers) are found as in a terminal.
	// After the heartbeat starts, so a slow shell profile can't delay status.
	pathStart := time.Now()
	if err := saveLoginPath(a.Layout.LoginPath()); err != nil {
		logf("login shell PATH: %v (keeping %s)", err, os.Getenv("PATH"))
	} else {
		logf("login shell PATH added (%s)", time.Since(pathStart).Round(100*time.Millisecond))
	}
	// Know the plan's usage before the first run (and for frontends to show).
	go func() {
		if err := refreshUsage(ctx, a); err != nil {
			logf("usage: %v", err)
		}
	}()

	// Hooks run in this daemon too: their watchers, and their runs through
	// the dispatcher (see events.go).
	ev := newEvents(a, reload)
	// A change to what it runs makes a pass at once. Its first pass covers
	// a wake left from before it started.
	wake := newWaker()
	ev.wake = wake.poke
	_ = os.Remove(a.Layout.WakeRequest())
	go watchWake(ctx, a.Layout.WakeRequest(), wake)
	recordAgentProblem(a.Layout)
	remotes := newRemoteKeeper(a.Layout)
	setup := &setupNotifier{}
	apps := &appKeeper{}
	checked := gapChecks{}
	s := &scheduler.Scheduler{
		StatePath: a.Layout.SchedulerState(),
		Jobs: func() ([]scheduler.Job, error) {
			cur, err := reload()
			if err != nil {
				return nil, err
			}
			// What the OS allows the app, before anything is judged by it
			// (what a change affects starts afresh).
			recordPermissions(cur, ev, time.Now())
			jobs, problems, err := scheduledJobs(cur)
			if err != nil {
				return nil, err
			}
			// Before due occurrences are handled, so each one's nextRunAt has already
			// moved on: a nextRunAt left in the past means the scheduler stalled.
			now := time.Now()
			if err := runstatus.Sync(cur.Layout.RunStatus(), allSetups(cur, jobs, problems, checked, now), now); err != nil {
				logf("run status: %v", err)
			}
			apps.keep(ctx, cur, time.Now()) // before setup: an app it opens isn't a step left
			recordSetup(cur, setup)
			ev.sync(ctx, cur)
			remotes.sync(ctx, cur.Config.Remotes)
			return jobs, nil
		},
		Run: func(ctx context.Context, j scheduler.Job, occ occurrence.Occurrence, queuedAt *time.Time) {
			name := j.Name
			// Anything that stops the routine from running is recorded as a
			// failed run, not just logged: the occurrence is already handled.
			fail := func(err error) {
				logf("%s: %v", name, err)
				run := runOutcome(occ.At, time.Now(), nil, err)
				run.QueuedAt = queuedAt
				recordRun(a, name, occ, run, nil)
			}
			cur, err := reload()
			if err != nil {
				fail(err)
				return
			}
			x, err := cur.Find(name)
			if err != nil {
				fail(err)
				return
			}
			if !untilFullyAwake(ctx, name) {
				fail(errors.New("interrupted before it started (the scheduler stopped while waiting for the computer to wake fully)"))
				return
			}
			logf("%s: running (due %s)", name, occ.At.Format("Mon 15:04"))
			res, err := cur.Run(ctx, x, RunOptions{
				Occurrence: occ, QueuedAt: queuedAt, StaleAfter: occ.At.Add(j.Staleness), Log: logWriter{name},
			})
			if err != nil {
				logf("%s: failed: %v", name, err)
				return
			}
			logf("%s: done [%s]", name, res.Line)
		},
		Queued: func(name string, occ occurrence.Occurrence, at time.Time) {
			logf("%s: queued behind another run (due %s)", name, occ.At.Format("Mon 15:04"))
			writeStatus(a, name, forOccurrence(runstatus.Run{StartedAt: at, QueuedAt: &at, Outcome: runstatus.OutcomeQueued}, occ))
		},
		Missed: func(name string, occ occurrence.Occurrence, late time.Duration) {
			logf("%s: missed its %s occurrence (%s late)", name, occ.At.Format("Mon 15:04"), late.Round(time.Minute))
			recordRun(a, name, occ, runstatus.Run{
				StartedAt: occ.At, Outcome: runstatus.OutcomeMissed,
				Reason: fmt.Sprintf("not run at %s (computer asleep or off?); %s late is past the staleness window",
					occ.At.Format("Mon 15:04"), late.Round(time.Minute)),
			}, nil)
		},
	}

	go stopWaiting(ctx, a, s, ev.disp)
	go servePermissionRequests(ctx, a, ev, reload, newFollower(wake))

	lastPrune := time.Time{}
	lastTick := time.Now()
	updates := newAutoUpdater()
	for {
		// Just woken: the network can take a few seconds to come back, and
		// a run that starts without it fails.
		if slept := sysenv.SleptSince(lastTick); slept >= sysenv.SleepGap {
			logf("the computer woke up (asleep %s)", slept.Round(time.Minute))
			sleepCtx(ctx, WakeSettle) // if ctx ends meanwhile, the select below stops the daemon
		}
		lastTick = time.Now()
		// A scheduler that can't work (e.g. the config doesn't load) is a
		// problem in run status, so health turns red; cleared once it works.
		problem := ""
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			logf("scheduler: %v", err)
			problem = err.Error()
		}
		if err := runstatus.SetProblem(statusPath, problem, time.Now()); err != nil {
			logf("run status: %v", err)
		}
		if err := syncWaiting(a.Layout, time.Now()); err != nil {
			logf("run status: notifications waiting: %v", err)
		}
		notifyTurnedRed(a, time.Now())
		if time.Since(lastPrune) > time.Hour {
			if cur, err := reload(); err == nil {
				pruneHistory(cur)
			}
			lastPrune = time.Now()
		}
		// After the pass, so run status says what's running and due.
		if ctx.Err() == nil {
			updates.pass(ctx, a, time.Now())
		}
		select {
		case <-ctx.Done():
			// Runs in progress were cancelled with ctx: let them record how they ended.
			done := make(chan struct{})
			go func() { s.Wait(); ev.stop(); remotes.stop(); close(done) }()
			select {
			case <-done:
			case <-time.After(30 * time.Second):
				logf("runs still going after 30s; they'll be marked interrupted on the next start")
			}
			logf("daemon stopped")
			return nil
		case <-time.After(TickInterval):
		case <-wake.c:
		}
	}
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
	jobs, problems, err := scheduledJobs(a)
	if err != nil {
		return err
	}
	return errors.Join(waitErr, runstatus.Sync(a.Layout.RunStatus(), allSetups(a, jobs, problems, nil, now), now))
}

// allSetups are the routines' setups (statusSetups) and the hooks', with
// the gaps checked works out (none: those recorded are kept).
func allSetups(a *App, jobs []scheduler.Job, problems map[string]string, checked gapChecks, now time.Time) map[string]runstatus.Setup {
	setups := statusSetups(jobs, problems, now)
	// A routine whose only problem is that it isn't trusted is setup's to
	// turn on, not a reason of its own.
	if all, _, err := a.All(); err == nil {
		for _, x := range all {
			if s, ok := setups[x.Name()]; ok && s.Problem != "" && OnlyTrust(a.Assess(x).All()) {
				s.TurnOn = true
				setups[x.Name()] = s
			}
		}
	}
	for name, setup := range hookSetups(a) {
		setups[name] = setup
	}
	withGaps(a, setups, checked, now)
	return setups
}

// gapChecks are when the daemon last worked out each one's gaps, and from
// what config and time on.
type gapChecks map[string]gapCheck

type gapCheck struct {
	c  RunConfig
	on string
	at time.Time
}

// withGaps adds to the setups of routines and hooks the gaps checked has
// to work out: those whose config or time on changed since, or that it
// last worked out GapsRefresh ago (with no checked, none). The others keep
// the gaps recorded.
func withGaps(a *App, setups map[string]runstatus.Setup, checked gapChecks, now time.Time) {
	all, _, _ := a.All()
	hooks, _, _ := a.Hooks()
	for _, x := range append(all, hooks...) {
		s, ok := setups[x.Name()]
		if !ok {
			continue
		}
		s.KeepGaps = true
		if c, err := x.runConfig(a); err == nil && checked != nil {
			on, _, _ := scheduler.LoadOn(a.Layout.SchedulerState(), x.Name())
			was, seen := checked[x.Name()]
			cur := gapCheck{c: c, on: fmt.Sprint(on), at: now}
			if !seen || was.c != cur.c || was.on != cur.on || now.Sub(was.at) >= GapsRefresh {
				if gaps, err := a.gapsOf(x.Name(), c, nil, now); err == nil {
					s.Gaps, s.OldestGap = runstatus.GapsOf(gaps)
					s.KeepGaps = false
					checked[x.Name()] = cur
				}
			}
		}
		s.CatchingUp = a.CatchingUp(x.Name())
		setups[x.Name()] = s
	}
}

// statusSetups is how each routine is set up, for runstatus.Sync: enabled,
// next occurrence, and why it can't be scheduled (broken file or settings).
func statusSetups(jobs []scheduler.Job, problems map[string]string, now time.Time) map[string]runstatus.Setup {
	setups := map[string]runstatus.Setup{}
	for _, j := range jobs {
		setup := runstatus.Setup{Enabled: j.Enabled}
		if j.Enabled {
			if next, err := occurrence.Next(j.Schedule, now); err == nil {
				setup.NextRunAt = &next.At
			}
		}
		setups[j.Name] = setup
	}
	for name, problem := range problems {
		setups[name] = runstatus.Setup{Enabled: true, Problem: problem}
	}
	return setups
}

// scheduledJobs is every routine of either kind with its effective
// settings, plus why the others can't be scheduled (by routine name). Jobs
// always have valid schedules; one waiting to be turned on (its only
// problem is trust) is a job that's off, so it has no occurrences.
func scheduledJobs(a *App) ([]scheduler.Job, map[string]string, error) {
	if err := a.InitTrust(); err != nil {
		return nil, nil, err
	}
	all, broken, err := a.All()
	if err != nil {
		return nil, nil, err
	}
	problems := map[string]string{}
	for _, b := range broken {
		problems[b.Name] = b.Err.Error()
	}
	jobs := make([]scheduler.Job, 0, len(all))
	for _, x := range all {
		rd := a.Assess(x)
		c := rd.Config
		if problem := scheduleProblem(rd); problem != "" {
			problems[x.Name()] = problem
			if !OnlyTrust(rd.All()) {
				continue
			}
			c.Enabled = false // waiting to be turned on: off, as if paused
		}
		jobs = append(jobs, job(x, c))
	}
	hooks, _, err := a.Hooks()
	if err != nil {
		return nil, nil, err
	}
	for _, x := range hooks {
		if rd := a.Assess(x); rd.ConfigErr == nil {
			jobs = append(jobs, job(x, rd.Config))
		}
	}
	return jobs, problems, nil
}

func job(x Runnable, c RunConfig) scheduler.Job {
	return scheduler.Job{Name: x.Name(), Enabled: c.Enabled, Schedule: c.Schedule, Staleness: c.Staleness, Parallel: !c.Queued,
		Window: c.CatchUpWindow, StandsAlone: c.StandsAlone}
}

// scheduleProblem is why a routine can't be scheduled ("" when it can): its
// settings don't resolve or its schedule doesn't parse, or, when it's enabled
// and scheduled, what keeps it from running (a missing folder or server, or
// it isn't trusted).
func scheduleProblem(rd Readiness) string {
	c := rd.Config
	if rd.ConfigErr != nil {
		return rd.ConfigErr.Error()
	}
	if c.Schedule == "" {
		return ""
	}
	if err := occurrence.Valid(c.Schedule); err != nil {
		return err.Error()
	}
	if !c.Enabled {
		return ""
	}
	var why []string
	for _, p := range rd.All() {
		why = append(why, p.Text)
	}
	return strings.Join(why, "; ")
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

// stopWaiting stops runs still waiting in the scheduler's queue, or a hook's
// in the dispatcher's, when a stop request for them comes in (runs already
// handed over watch for it themselves): they're taken out of the queue and
// recorded as stopped.
func stopWaiting(ctx context.Context, a *App, s *scheduler.Scheduler, d *dispatch.Dispatcher) {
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
			occ, queuedAt, ok := s.Drop(name)
			if !ok {
				due, dropped := d.Drop(name)
				if !dropped {
					continue
				}
				occ, queuedAt = due.Occurrence, due.QueuedAt
			}
			_ = os.Remove(filepath.Join(dir, name))
			logf("%s: stopped while waiting for its turn", name)
			now := time.Now()
			recordRun(a, name, occ, runstatus.Run{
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
