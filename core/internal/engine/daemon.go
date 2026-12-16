package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

func (a *App) Daemon(ctx context.Context) error {
	defer keepShipped()()
	ctx, done := daemonContext(ctx, a)
	defer done()
	unlock, err := lockAlone(ctx, a.Layout.DaemonLock())
	if err != nil {
		return errors.New("another " + product.Command + " daemon is already running")
	}
	defer unlock()
	logf("daemon started (config %s)", a.Layout.Config())
	wake, changed := newWaker(), newWaker()
	var judged *judging
	defer a.keepState(func(b *App, c StateChange) error { return judged.apply(b, c) })()
	reload := func() (*App, error) {
		b, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
		if b != nil {
			b.perPass, b.passNow, b.keeps = true, wake.poke, true
		}
		return b, err
	}
	live := a.held().gathering()
	load := func() error {
		b, err := reload()
		if err == nil {
			live.load(b)
		}
		return err
	}
	judged = newJudging(live)
	a.passNow = wake.poke
	a.recordInterrupted(true)
	a.prepare()

	pl := newPipeline(ctx, a)
	pl.wake = wake.poke
	gatherers := live.top().gatherers
	pl.gatherers = gatherers
	go keepAlive(ctx, judged)
	asked := &daemonSocket{load: load, judge: judged.judge, latest: judged.now, ready: judged.ready, changed: changed.poke, gatherAll: func(ctx context.Context) { pl.runNowAndWait(ctx, gatherers...) },
		apply: a.change, run: func(rctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
			return q.run(rctx, ctx, a.held(), log)
		}, answerOf: func(ctx context.Context, q question) (any, error) { return q.answer(ctx, a.held()) }, startedAt: time.Now()}
	if err := asked.listen(ctx, a.Layout.DaemonSocket()); err != nil {
		return fmt.Errorf("listening for commands: %w", err)
	}
	recordAgentProblem(a.Layout)
	remotes := newRemoteKeeper(a.Layout)
	remotes.changed, remotes.change, remotes.notes = wake.poke, a.change, a.notesOf
	live.remotes = remotes.list
	pass := passer(ctx, load, live, pl, remotes)
	go stopWaiting(ctx, a, pl.disp)
	go servePermissionRequests(ctx, a, newFollower(changed))

	lastPrune, lastTick := time.Time{}, time.Now()
	updates := newAutoUpdater()
	for {
		if slept := sysenv.SleptSince(lastTick); slept >= sysenv.SleepGap {
			logf("the computer woke up (asleep %s)", slept.Round(time.Minute))
			sysenv.Wait(ctx, WakeSettle)
		}
		lastTick = time.Now()
		a.tick(ctx, pl, pass, live, judged)
		if live.grew.Swap(false) {
			pl.runNow(ctx, gatherers...)
		}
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
		case <-changed.c:
			pl.runNow(ctx, gatherers...)
		}
	}
}

func lockAlone(ctx context.Context, path string) (func(), error) {
	deadline := time.Now().Add(time.Second)
	for {
		unlock, err := filelock.Lock(path, false)
		if err == nil || time.Now().After(deadline) || !sysenv.Wait(ctx, 50*time.Millisecond) {
			return unlock, err
		}
	}
}

func (a *App) recordInterrupted(starting bool) {
	f, err := a.RunFacts()
	if err != nil {
		logf("run status: %v", err)
		return
	}
	for name, r := range f.Hooks {
		run, now := r.LastRun, time.Now()
		interrupted := run != nil && (run.Outcome == runstatus.OutcomeRunning || starting && run.Outcome == runstatus.OutcomeQueued)
		if !interrupted || filelock.Held(a.Layout.HookLock(name)) {
			continue
		}
		run.Reason, run.ReasonSays = "interrupted: the scheduler stopped during the run", said.Text{}
		if run.Outcome == runstatus.OutcomeQueued {
			run.Reason = "interrupted: the scheduler stopped while the run waited for its turn"
		}
		run.FinishedAt, run.Outcome = &now, runstatus.OutcomeFailed
		logf("%s: %s", name, run.Reason)
		run.Origin = cmp.Or(run.Origin, occurrence.StoredClock)
		run.Hook, run.Occurrence = name, occurrence.Key(time.Time{})
		if run.For != nil {
			run.Occurrence = occurrence.Key(*run.For)
		}
		writeRun(a, *run, nil, nil, true)
		afterRecord(a, name, nil, nil)
	}
}

func (a *App) prepare() {
	if err := a.Layout.migrateOnce(a.Plugins.Secrets); err != nil {
		logf("migrating what an earlier version left: %v", err)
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
}

func passer(ctx context.Context, load func() error, live *graph, pl *pipeline, remotes *remoteKeeper) func() (*pass, error) {
	apps, checked := &appKeeper{}, gapChecks{}
	return func() (*pass, error) {
		if err := load(); err != nil {
			return nil, err
		}
		cur := live.current()
		recordDependencies(cur, pl, time.Now())
		now := time.Now()
		p, err := live.plan(pl, checked, now)
		if err != nil {
			return nil, err
		}
		recoverHolds(ctx, cur)
		apps.keep(ctx, cur, time.Now())
		pl.sync(ctx, cur, p)
		remotes.sync(ctx, cur.Config.Remotes, cur.remoteOtherApps())
		p.app, p.now = cur, time.Now()
		return p, nil
	}
}

func (a *App) tick(ctx context.Context, pl *pipeline, plan func() (*pass, error), live *graph, judged *judging) {
	var problem said.Text
	p, err := plan()
	if err == nil {
		err = pl.tick(ctx, p)
	}
	if err != nil && ctx.Err() == nil {
		logf("scheduler: %v", err)
		problem = said.TextOf(err)
	}
	a.recordInterrupted(false)
	live.scheduler.Store(&problem)
	if _, err := judged.judge(true); err != nil {
		logf("run status: %v", err)
	}
	judged.started()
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

func keepAlive(ctx context.Context, j *judging) {
	t := time.NewTicker(HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			j.heartbeat(now.Add(HeartbeatTTL))
		}
	}
}

type pass struct {
	app       *App
	hooks     []*Hook
	clocked   []clock.Hook
	listening map[string][]*automationRun
	now       time.Time
}

func (g *graph) plan(pl *pipeline, checked gapChecks, now time.Time) (*pass, error) {
	a := g.current()
	p := &pass{listening: map[string][]*automationRun{}, now: now}
	all, _, err := a.Runnables()
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		rd := g.assess(x)
		p.add(pl, a, x, rd)
		a.checkGaps(x, rd, checked, now)
	}
	return p, nil
}

func (p *pass) add(pl *pipeline, a *App, x *Automation, rd Readiness) {
	on, ok := x.given(rd)
	if !ok {
		return
	}
	c := rd.Config
	r := &automationRun{p: pl, a: a, x: x, c: c}
	h := &Hook{Name: x.Name(), Trigger: Trigger{On: x.On(), Trigger: c.Trigger}, Queued: c.Queued, Action: r}
	p.hooks = append(p.hooks, h)
	p.clocked = append(p.clocked, clock.Hook{Name: h.Name, Trigger: c.Trigger, On: on, Keep: c.kept(), Parallel: !c.Queued})
	if hears := h.Trigger.On; on && hears != nil {
		p.listening[hears.Stream] = append(p.listening[hears.Stream], r)
	}
}

type gapChecks map[string]gapCheck

type gapCheck struct {
	c  RunConfig
	on string
	at time.Time
}

func (a *App) checkGaps(x *Automation, rd Readiness, checked gapChecks, now time.Time) {
	name := x.Name()
	if rd.broken || checked == nil {
		return
	}
	on, _, _ := clock.Listening(a.Layout.SchedulerState(), name)
	was, seen := checked[name]
	c := rd.Config
	c.LLM = nil
	cur := gapCheck{c: c, on: fmt.Sprint(on), at: now}
	if seen && was.c == cur.c && was.on == cur.on && now.Sub(was.at) < GapsRefresh {
		return
	}
	if gaps, err := a.gapsOf(x, rd.Config, nil, now); err == nil {
		if err := a.change(&foundGaps{Name: name, Gaps: gaps}); err != nil {
			logf("run status: %v", err)
		}
		checked[name] = cur
	}
}

func pruneHistory(a *App) {
	if err := a.change(&notificationsPruned{At: time.Now()}); err != nil {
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
			stopped := stoppedWaiting(due.QueuedAt, "")
			stopped.Reason = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()
			recordRun(a, nil, due.Occurrence, stopped, nil)
		}
	}
}
