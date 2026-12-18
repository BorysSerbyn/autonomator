package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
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
	asked := &daemonSocket{ready: make(chan struct{}), startedAt: time.Now()}
	if err := asked.listen(ctx, a.Layout.DaemonSocket()); err != nil {
		return fmt.Errorf("listening for commands: %w", err)
	}
	a.read()
	if a.graph == nil {
		a.graph = newGraph()
	}
	live := a.graph.readSaved(a).load(a)
	_ = readBackend(ctx, a, live.top())
	_ = readDataFolder(ctx, a, live.top())
	reload := func() (*App, error) {
		b, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
		if b != nil {
			b.read()
			b.graph = live
		}
		return b, err
	}
	var loads sync.Mutex
	load := func() error {
		loads.Lock()
		defer loads.Unlock()
		b, err := reload()
		if err == nil {
			top := live.load(b).top()
			_ = readBackend(ctx, b, top)
			_ = readDataFolder(ctx, b, top)
			if err := b.RecordMatchedInstalls(); err != nil {
				logf("templates: matching installs to their templates: %v", err)
			}
		}
		return err
	}
	live.gathering(a.Layout, load).choring().reacting()
	judged := newJudging(live)
	a.recordInterrupted()
	a.prepare()

	pl := newPipeline(ctx, a)
	live.onEachChange(func() {
		if _, err := judged.judge(); err != nil {
			logf("run status: %v", err)
		}
		pl.wake.poke()
	})
	pl.runNowAndWait(ctx, live.top().readingLoginPath, live.top().readingRuns)
	gatherers := live.top().gatheringHooks()
	live.checkPermissions()
	go keepAlive(ctx, judged)
	asked.daemon = &daemon{live: live, judged: judged, pl: pl, load: load, gatherers: gatherers,
		permissions: newPermissionRequests(ctx, live, func() { pl.runNowAndWait(ctx, live.top().checkingPermissions) })}
	plan := passer(ctx, load, live, pl)

	var planned *pass
	replan := true
	for {
		planned = a.tick(ctx, pl, plan, planned, replan, live, judged)
		replan = true
		asked.started()
		if live.regather.Swap(false) {
			pl.runNow(ctx, gatherers...)
		}
		select {
		case <-ctx.Done():
			shutdown(pl)
			return nil
		case <-time.After(TickInterval):
			replan = false
		case <-pl.wake.c:
		}
	}
}

type daemon struct {
	live        *graph
	judged      *judging
	pl          *pipeline
	permissions *permissionRequests
	load        func() error
	gatherers   []*Hook
}

func (d *daemon) changed(ctx context.Context) (*runstatus.Status, error) {
	err := d.load()
	d.live.readSignIns(ctx)
	d.pl.runNowAndWait(ctx, d.live.top().readingRuns)
	d.live.regather.Store(true)
	d.pl.wake.poke()
	if err != nil {
		return nil, err
	}
	return d.judged.judge()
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

func (a *App) recordInterrupted() {
	f, err := a.RunFacts()
	if err != nil {
		logf("run status: %v", err)
		return
	}
	for name, r := range f.Hooks {
		run, now := r.LastRun, time.Now()
		if run == nil || run.Outcome != runstatus.OutcomeRunning && run.Outcome != runstatus.OutcomeQueued {
			continue
		}
		run.Reason, run.ReasonSays = "interrupted: the daemon stopped during the run", said.Text{}
		if run.Outcome == runstatus.OutcomeQueued {
			run.Reason = "interrupted: the daemon stopped while the run waited for its turn"
		}
		run.FinishedAt, run.Outcome = &now, runstatus.OutcomeFailed
		logf("%s: %s", name, run.Reason)
		run.Origin = cmp.Or(run.Origin, occurrence.StoredClock)
		run.Hook, run.Occurrence = name, occurrence.Key(time.Time{})
		if run.For != nil {
			run.Occurrence = occurrence.Key(*run.For)
		}
		archive(a, *run, nil, nil)
	}
}

func (a *App) prepare() {
	if err := a.Layout.migrateOnce(a.Plugins.Secrets); err != nil {
		logf("migrating what an earlier version left: %v", err)
	}
}

func passer(ctx context.Context, load func() error, live *graph, pl *pipeline) func() (*pass, error) {
	return func() (*pass, error) {
		if live.current() == nil {
			if err := load(); err != nil {
				return nil, err
			}
		}
		cur := live.current()
		now := time.Now()
		p, err := live.plan(now)
		if err != nil {
			return nil, err
		}
		pl.sync(ctx, cur, p)
		p.app, p.now = cur, time.Now()
		return p, nil
	}
}

func (a *App) tick(ctx context.Context, pl *pipeline, plan func() (*pass, error), p *pass, replan bool, live *graph, judged *judging) *pass {
	var problem said.Text
	var err error
	if replan || p == nil {
		p, err = plan()
	} else {
		p.app, p.now = live.current(), time.Now()
	}
	if err == nil {
		err = pl.tick(ctx, p)
	}
	if err != nil && ctx.Err() == nil {
		logf("daemon: %v", err)
		problem = said.TextOf(err)
	}
	read := daemonReading{problem: problem}
	states := pl.runner.States()
	for _, r := range live.ownStreams() {
		if s := states[r.Stream.Name]; s != nil && !s.Failing().IsZero() {
			read.streamsFailing = append(read.streamsFailing, said.T("can't "+r.Stream.Name+": ", s.Failing()))
		}
	}
	live.top().daemon.Store(&read)
	if _, err := judged.judge(); err != nil {
		logf("run status: %v", err)
	}
	return p
}

func shutdown(pl *pipeline) {
	done := make(chan struct{})
	go func() { pl.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		programs.KillRunning()
		logf("runs still going after 30s were killed; they'll be marked interrupted on the next start")
	}
	logf("daemon stopped")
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
	given     map[string]bool
	clocked   []clock.Hook
	listening map[string][]*automation
	now       time.Time
}

func (g *graph) plan(now time.Time) (*pass, error) {
	a := g.current()
	p := &pass{given: map[string]bool{}, listening: map[string][]*automation{}, now: now}
	all, _, err := a.Runnables()
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		rd := g.assess(x)
		p.add(x, rd)
	}
	return p, nil
}

func (p *pass) add(x *Automation, rd Readiness) {
	on, ok := x.given(rd)
	if !ok {
		return
	}
	h := rd.node.hook
	p.given[h.Name] = true
	p.clocked = append(p.clocked, clock.Hook{Name: h.Name, Trigger: h.Trigger().Trigger, On: on, Keep: rd.Config.gapWindow(), Parallel: !h.Queued()})
	if hears := h.Trigger().On; on && hears != nil {
		p.listening[hears.Stream] = append(p.listening[hears.Stream], rd.node)
	}
}
