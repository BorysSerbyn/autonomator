package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	TickInterval      = 30 * time.Second
	HeartbeatInterval = 10 * time.Second
	HeartbeatTTL      = time.Minute
	GapsRefresh       = 5 * time.Minute
	WakeSettle        = 15 * time.Second
	awakePoll         = 15 * time.Second
)

var refreshUsage = func(ctx context.Context, a *App) error { _, err := a.Usage(ctx, time.Now()); return err }

func (a *App) Daemon(ctx context.Context) error {
	ctx, done := daemonContext(ctx, a)
	defer done()
	unlock, err := filelock.Lock(a.Layout.DaemonLock(), false)
	if err != nil {
		return errors.New("another " + product.Command + " daemon is already running")
	}
	defer unlock()
	logf("daemon started (config %s)", a.Layout.Config())
	a.recordInterrupted(true)
	go heartbeat(ctx, a.Layout.RunStatus())
	a.prepare(ctx)

	reload := func() (*App, error) { return Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets) }
	pl := newPipeline(ctx, a, reload)
	wake := newWaker()
	pl.wake = wake.poke
	_ = os.Remove(a.Layout.WakeRequest())
	go watchWake(ctx, a.Layout.WakeRequest(), wake)
	recordAgentProblem(a.Layout)
	remotes := newRemoteKeeper(a.Layout)
	pass := passer(ctx, reload, pl, remotes)
	go stopWaiting(ctx, a, pl.disp)
	go servePermissionRequests(ctx, a, pl, reload, newFollower(wake))

	lastPrune, lastTick := time.Time{}, time.Now()
	updates := newAutoUpdater()
	for {
		if slept := sysenv.SleptSince(lastTick); slept >= sysenv.SleepGap {
			logf("the computer woke up (asleep %s)", slept.Round(time.Minute))
			sysenv.Wait(ctx, WakeSettle)
		}
		lastTick = time.Now()
		a.tick(ctx, pl, pass)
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
			shutdown(pl, remotes)
			return nil
		case <-time.After(TickInterval):
		case <-wake.c:
		}
	}
}

func (a *App) recordInterrupted(starting bool) {
	marked, err := runstatus.MarkInterrupted(a.Layout.RunStatus(), time.Now(), func(name string, run runstatus.Run) bool {
		return (starting || run.Outcome == runstatus.OutcomeRunning) && !filelock.Held(a.Layout.RoutineLock(name))
	})
	if err != nil {
		logf("run status: %v", err)
	}
	for name, run := range marked {
		logf("%s: %s", name, run.Reason)
		run.Origin = cmp.Or(run.Origin, occurrence.StoredClock)
		f := ranFor{origin: run.Origin, key: occurrence.Key(time.Time{})}
		if run.For != nil {
			f.key = occurrence.Key(*run.For)
		}
		s, _ := subjectNamed(a.Layout, name)
		writeRun(a, s, f, run, nil, true)
		afterRecord(a, name, nil, nil)
	}
}

func (a *App) prepare(ctx context.Context) {
	if err := a.migrateNamespace(); err != nil {
		logf("routine and hook files: %v", err)
	}
	if err := a.replaceAppProcesses(); err != nil {
		logf("apps: %v", err)
	}
	if err := a.Layout.MoveFormerPaths(); err != nil {
		logf("streams' folders: %v", err)
	}
	if err := (settings.Store{Path: a.Layout.Config()}).MigrateFile(); err != nil {
		logf("settings: %v", err)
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

func passer(ctx context.Context, reload func() (*App, error), pl *pipeline, remotes *remoteKeeper) func() (*pass, error) {
	setup, apps, checked := &setupNotifier{}, &appKeeper{}, gapChecks{}
	return func() (*pass, error) {
		cur, err := reload()
		if err != nil {
			return nil, err
		}
		recordDependencies(cur, pl, time.Now())
		now := time.Now()
		p, err := cur.plan(checked, now)
		if err != nil {
			return nil, err
		}
		if err := runstatus.Sync(cur.Layout.RunStatus(), p.setups, now); err != nil {
			logf("run status: %v", err)
		}
		recoverHolds(ctx, cur)
		apps.keep(ctx, cur, time.Now())
		recordSetup(cur, setup)
		pl.sync(ctx, cur, p.listening)
		remotes.sync(ctx, cur.Config.Remotes)
		p.now = time.Now()
		return p, nil
	}
}

func (a *App) tick(ctx context.Context, pl *pipeline, plan func() (*pass, error)) {
	problem := ""
	p, err := plan()
	if err == nil {
		err = pl.tick(ctx, p)
	}
	if err != nil && ctx.Err() == nil {
		logf("scheduler: %v", err)
		problem = err.Error()
	}
	a.recordInterrupted(false)
	if err := runstatus.SetProblem(a.Layout.RunStatus(), problem, time.Now()); err != nil {
		logf("run status: %v", err)
	}
	if err := syncWaiting(a.Layout, time.Now()); err != nil {
		logf("run status: notifications waiting: %v", err)
	}
	notifyTurnedRed(a, time.Now())
}

func shutdown(pl *pipeline, remotes *remoteKeeper) {
	done := make(chan struct{})
	go func() { pl.stop(); remotes.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		programs.KillRunning()
		logf("runs still going after 30s were killed; they'll be marked interrupted on the next start")
	}
	logf("daemon stopped")
}

func untilFullyAwake(ctx context.Context, name string) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	for !sysenv.FullyAwake() {
		if !sysenv.Wait(ctx, awakePoll) {
			return false
		}
	}
	return sysenv.Wait(ctx, WakeSettle)
}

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

func (a *App) SyncStatus(now time.Time) error {
	waitErr := syncWaiting(a.Layout, now)
	if _, initialized, err := a.trustStore().Load(); err != nil || !initialized {
		return errors.Join(waitErr, err)
	}
	p, err := a.plan(nil, now)
	if err != nil {
		return err
	}
	return errors.Join(waitErr, runstatus.Sync(a.Layout.RunStatus(), p.setups, now))
}

type pass struct {
	clocked   []clock.Hook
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
		installations, broken, err := a.group(g)
		if err != nil {
			return nil, err
		}
		for _, b := range broken {
			p.setups[b.Name] = runstatus.Setup{Hook: hookGroup(g), Enabled: true, Problem: b.Err.Error()}
		}
		for _, x := range as[*Hook](installations) {
			rd := a.Assess(x)
			p.add(a, x, rd)
			p.setups[x.Name()] = a.withGaps(x, rd, p.setups[x.Name()], checked, now)
		}
	}
	return p, nil
}

func (p *pass) add(a *App, x *Hook, rd Readiness) {
	st := x.trigger.standing(a, x, rd, p.now)
	name, c := x.Name(), rd.Config
	p.setups[name] = st.setup
	if !st.onClock {
		return
	}
	p.clocked = append(p.clocked, clock.Hook{Name: name, Trigger: c.Trigger, On: st.on, Keep: c.kept(), Parallel: !c.Queued})
	if st.hears != nil {
		p.listening[st.hears.Stream] = append(p.listening[st.hears.Stream], listener{x: x, on: *st.hears, c: c})
	}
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
	on, _, _ := clock.Listening(a.Layout.SchedulerState(), name)
	was, seen := checked[name]
	c := rd.Config
	c.LLM = nil
	cur := gapCheck{c: c, on: fmt.Sprint(on), at: now}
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
			continue
		}
		for _, e := range entries {
			asked, err := e.Info()
			if err != nil {
				continue
			}
			due, ok := d.Drop(e.Name(), asked.ModTime())
			if !ok {
				continue
			}
			logf("%s: stopped while waiting for its turn", e.Name())
			recordRun(a, nil, due.Occurrence, stoppedWaiting(due.QueuedAt, "stopped on request ("+product.Command+" stop) while waiting for its turn"), nil)
		}
	}
}

func recordSetup(a *App, n *setupNotifier) {
	now := time.Now()
	left, read, err := a.RecordSetup(now)
	if err != nil {
		logf("%v", err)
	}
	if read {
		n.record(a, left, now)
	}
}
