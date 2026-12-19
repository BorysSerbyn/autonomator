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
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const (
	HeartbeatInterval = 10 * time.Second
	HeartbeatTTL      = time.Minute
)

type Beside struct {
	Doing string
	Start func(ctx context.Context) (wait func(), err error)
}

func (a *App) Daemon(ctx context.Context, beside ...Beside) error {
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
	working, refuse := context.WithCancelCause(ctx)
	if err := a.Layout.migratedByNewer(); err != nil {
		refuse(err)
	} else {
		a.work(working, refuse, asked, beside)
	}
	if ctx.Err() != nil {
		return nil
	}
	why := context.Cause(working)
	logf("daemon: it can't work: %v", why)
	d := refusing(a, why)
	if was := asked.daemon.Swap(d); was != nil {
		was.judged.handOver()
	}
	asked.started()
	keepAlive(ctx, d.judged)
	return nil
}

func (a *App) work(ctx context.Context, refuse context.CancelCauseFunc, asked *daemonSocket, beside []Beside) {
	if a.graph == nil {
		a.graph = newGraph()
	}
	live := a.graph.readSaved(a)
	defer startBeside(ctx, live.top(), beside)()
	if err := load(live, refuse); err != nil {
		logf("loading what's installed: %v", err)
	}
	d := &daemon{live: live, judged: newJudging(live)}
	live.gathering(a.Layout, func() error { return load(live, refuse) }).choring().reacting()
	a.recordInterrupted()

	d.pl = newPipeline(ctx, a)
	live.onEachChange(func() {
		if _, err := d.judged.judge(); err != nil {
			logf("run status: %v", err)
		}
		d.pl.wake.poke()
	}, func(ctx context.Context) error {
		_, err := d.changed(ctx)
		return err
	}, d.act)
	d.readLocally(ctx, readingLoginPath)
	live.checkPermissions()
	go keepAlive(ctx, d.judged)
	d.permissions = newPermissionRequests(ctx, live, func() { d.pl.runNowAndWait(ctx, live.hook(checkingPermissions)) })
	asked.daemon.Store(d)

	var planned *pass
	replan := true
	for {
		planned = d.tick(ctx, planned, replan)
		replan = true
		asked.started()
		if live.regather.Swap(false) {
			d.pl.runNow(ctx, live.top().gatheringHooks()...)
		}
		select {
		case <-ctx.Done():
			shutdown(d.pl)
			return
		case <-time.After(clock.TickInterval):
			replan = false
		case <-d.pl.wake.c:
		}
	}
}

type daemon struct {
	live        *graph
	judged      *judging
	pl          *pipeline
	permissions *permissionRequests
	refused     error
}

func refusing(a *App, why error) *daemon {
	g := newGraph()
	g.on.Store(a)
	g.hold(&appNode{})
	stopped := said.TextOf(why)
	g.top().stopped.Store(&stopped)
	d := &daemon{live: g, judged: newJudging(g), refused: why}
	if _, err := d.judged.judge(); err != nil {
		logf("run status: %v", err)
	}
	return d
}

func (d *daemon) changed(ctx context.Context) (*runstatus.Status, error) {
	g := d.live
	installations := g.hook(readingInstallations)
	d.pl.runNowAndWait(ctx, installations)
	d.readLocally(ctx)
	g.regather.Store(true)
	d.pl.wake.poke()
	if run := installations.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		return nil, errors.New(run.Reason)
	}
	return d.judged.judge()
}

func (d *daemon) readLocally(ctx context.Context, also ...string) {
	var hooks []*Hook
	for _, name := range append([]string{readingRuns, checkingSignIns, checkingBackend, checkingDataFolder, readingUpdate}, also...) {
		hooks = append(hooks, d.live.hook(name))
	}
	d.pl.runNowAndWait(ctx, hooks...)
}

func load(g *graph, refuse context.CancelCauseFunc) error {
	err := g.reload()
	a := g.current()
	migrating := g.apply(changing(func(g *graph) error { return a.Layout.migrateOnce(a.Plugins.Secrets, g) }))
	if errors.As(migrating, new(newerData)) {
		refuse(migrating)
	} else if migrating != nil {
		logf("migrating what an earlier version left: %v", migrating)
	}
	if err := a.RecordMatchedInstalls(); err != nil {
		logf("templates: matching installs to their templates: %v", err)
	}
	return err
}

func startBeside(ctx context.Context, n *appNode, beside []Beside) (wait func()) {
	var waits []func()
	failed := map[string]string{}
	for _, b := range beside {
		w, err := b.Start(ctx)
		if err != nil {
			logf("can't %s: %v", b.Doing, err)
			failed[b.Doing] = err.Error()
			continue
		}
		waits = append(waits, w)
	}
	n.beside.Store(&failed)
	return func() {
		for _, w := range waits {
			w()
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
		archive(a, history.Entry{Run: *run}, nil)
	}
}

func (d *daemon) tick(ctx context.Context, p *pass, replan bool) *pass {
	if replan || p == nil {
		p = d.live.plan(time.Now())
		d.pl.sync(ctx, p.app, p)
	}
	p.app, p.now = d.live.current(), time.Now()
	var stopped said.Text
	if err := d.pl.tick(ctx, p); err != nil && ctx.Err() == nil {
		stopped = said.TextOf(err)
	}
	if top := d.live.top(); top.clockStopped().String() != stopped.String() {
		logf("daemon: the clock: %s", cmp.Or(stopped.String(), "ticking again"))
		if err := d.live.apply(changing(func(g *graph) error { g.top().stopped.Store(&stopped); return nil })); err != nil {
			logf("daemon: %v", err)
		}
	}
	if _, err := d.judged.judge(); err != nil {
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

func (g *graph) plan(now time.Time) *pass {
	p := &pass{app: g.current(), given: map[string]bool{}, listening: map[string][]*automation{}, now: now}
	for _, rd := range g.assessed() {
		p.add(rd)
	}
	return p
}

func (p *pass) add(rd readiness) {
	on, ok := rd.given()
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

var owned sync.Map

func (a *App) OwnState() {
	if a.graph != nil {
		return
	}
	if g, ok := owned.Load(a.Layout.Data()); ok {
		a.graph = g.(*graph)
		return
	}
	a.graph = newGraph().readSaved(a)
	_ = load(a.graph, func(error) {})
	owned.Store(a.Layout.Data(), a.graph)
}
