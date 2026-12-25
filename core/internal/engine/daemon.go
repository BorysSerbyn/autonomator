package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const HeartbeatTTL = 2 * clock.TickInterval

func (a *App) Daemon(ctx context.Context, serve ServeMCP) error {
	defer keepShipped()()
	ctx, done := daemonContext(ctx, a)
	defer done()
	unlock, err := lockAlone(ctx, a.Layout.DaemonLock())
	if err != nil {
		return errors.New("another " + product.Command + " daemon is already running")
	}
	defer unlock()
	defer cappingDaemonLog()()
	logf("daemon started (config %s)", a.Layout.Config())
	asked := &daemonSocket{ready: make(chan struct{}), startedAt: time.Now()}
	stopListening, err := asked.listen(ctx, a.Layout.DaemonSocket())
	if err != nil {
		return fmt.Errorf("listening for commands: %w", err)
	}
	defer stopListening()
	if err := a.Layout.migratedByNewer(); err != nil {
		logf("daemon: %v", err)
		d := refusing(a, err, asked.ready)
		asked.daemon = d
		asked.started()
		d.keepRefusing(ctx)
		return nil
	}
	live := a.loadSaved()
	d := &daemon{live: live, judging: newJudging(live, asked.ready)}
	live.gathering.Store(true)
	live.judged = d.judging
	server := newMCPServer(ctx, serve)
	defer server.close()
	live.mcp = server
	if err := live.reload(); err != nil {
		logf("loading what's installed: %v", err)
	}
	d.pl = newPipeline(ctx, a)
	live.loop.onEachChange(func(changed []string, judge bool) func(context.Context) error {
		if judge {
			if err := d.judging.judge(); err != nil {
				logf("run status: %v", err)
			}
			d.pl.wake.poke()
		}
		return d.pl.heardChanges(ctx, changed)
	}, d.act, d.pl.runAndWait)
	if err := d.pl.runNowAndWait(ctx, live.mcpEndpoint().server); err != nil {
		logf("can't serve MCP: %v", err)
	}
	a.recordInterrupted()
	d.readLocally(ctx, live.loginShell().reader, live.permissionSystem().checker)
	_ = d.pl.runNowAndWait(ctx, live.loginShell().keeper)
	asked.daemon = d
	toRead, stopReading := context.WithCancel(ctx)
	var reading sync.WaitGroup
	reading.Go(func() { d.readEverything(toRead) })
	defer func() {
		stopReading()
		reading.Wait()
	}()

	heartbeat := time.NewTicker(clock.TickInterval)
	defer heartbeat.Stop()
	var planned *pass
	beat := true
	for {
		if err := a.Layout.migratedByNewer(); err != nil {
			logf("daemon: stopping, so that it starts again as the version that converted it, or refuses: %v", err)
			shutdown(d.pl)
			return err
		}
		planned = d.tick(ctx, planned, beat)
		beat = false
		asked.started()
		select {
		case <-ctx.Done():
			shutdown(d.pl)
			live.savedAtStop()
			return nil
		case <-heartbeat.C:
			beat = true
		case <-d.pl.wake.c:
		}
	}
}

func (a *App) loadSaved() *graph {
	if err := a.Layout.migrateOnce(a.Plugins.Secrets, nil); err != nil {
		logf("migrating what an earlier version left: %v", err)
	}
	return a.hold(newGraph()).readSaved(a)
}

func (a *App) hold(g *graph) *graph { return a.holding(g, theAppsParts) }

func (a *App) holding(g *graph, parts func(g *graph) []statustree.Node) *graph {
	g.app, a.graph = a, g
	a.Plugins.Listed = func() []plugins.Plugin { return g.config().read().plugins }
	a.Plugins.Writes = a.writesConfig
	return g.withTheApp(parts)
}

type daemon struct {
	live    *graph
	judging *judging
	pl      *pipeline
	refused error
}

func refusing(a *App, why error, ready <-chan struct{}) *daemon {
	g := a.holding(newGraph(), func(*graph) []statustree.Node { return []statustree.Node{&dataFolder{refused: why}} })
	_ = g.run(context.Background(), g.theApp().maker)
	return &daemon{live: g, judging: newJudging(g, ready), refused: why}
}

func (d *daemon) keepRefusing(ctx context.Context) {
	for {
		if err := d.judging.ticked(time.Now()); err != nil {
			logf("run status: %v", err)
		}
		if !sysenv.Wait(ctx, clock.TickInterval) {
			return
		}
	}
}

func (d *daemon) changed(ctx context.Context) error {
	d.readLocally(ctx)
	d.pl.wake.poke()
	return d.judging.judge()
}

func (d *daemon) readNow(ctx context.Context) error {
	defer d.pl.wake.poke()
	return errors.Join(d.pl.runNowAndWait(ctx, d.live.readingHooks()...), d.live.takeAll(ctx))
}

func (d *daemon) readEverything(ctx context.Context) {
	if err := errors.Join(d.pl.disp.Awaiting(ctx, d.pl.firstWakes())(ctx), d.readNow(ctx)); ctx.Err() != nil {
		return
	} else if err != nil {
		logf("reading everything as the daemon started: %v", err)
	}
	d.live.gathering.Store(false)
	if err := d.judging.judge(); err != nil {
		logf("run status: %v", err)
	}
}

func (d *daemon) readLocally(ctx context.Context, also ...*Hook) {
	hooks := append([]*Hook{d.live.backend().checker, d.live.dataFolder().checker, d.live.appUpdate().reader}, also...)
	for _, s := range all[*SignIn](d.live) {
		hooks = append(hooks, s.checker)
	}
	_ = d.pl.runNowAndWait(ctx, hooks...)
	_ = d.live.takeAll(ctx)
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
	for _, n := range all[*automation](a.graph) {
		for _, e := range n.hook.runs.Kept() {
			run, now := e.Run, time.Now()
			if run.Outcome != runstatus.OutcomeRunning && run.Outcome != runstatus.OutcomeQueued {
				continue
			}
			run.Reason, run.ReasonSays = "interrupted: the daemon stopped during the run", said.Text{}
			if run.Outcome == runstatus.OutcomeQueued {
				run.Reason = "interrupted: the daemon stopped while the run waited for its turn"
			}
			run.FinishedAt, run.Outcome = &now, runstatus.OutcomeFailed
			logf("%s: %s", n.name, run.Reason)
			run.Origin = cmp.Or(run.Origin, occurrence.StoredClock)
			filed, err := a.runEntry(e.ID)
			if err != nil {
				logf("%s: what its run was for is lost: %v", e.ID, err)
				filed = &e
			}
			filed.Run = run
			fileRun(a, *filed)
		}
	}
}

func (d *daemon) tick(ctx context.Context, p *pass, beat bool) *pass {
	if p == nil || !beat {
		p = d.live.plan(time.Now())
		d.pl.sync(ctx, p.app, p)
	}
	p.app, p.now = d.live.app, time.Now()
	d.pl.tick(ctx, p)
	if beat {
		if err := d.judging.ticked(p.now); err != nil {
			logf("run status: %v", err)
		}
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

type pass struct {
	app       *App
	given     map[string]bool
	clocked   []clock.Hook
	listening map[string][]*automation
	now       time.Time
}

func (g *graph) plan(now time.Time) *pass {
	p := &pass{app: g.app, given: map[string]bool{}, listening: map[string][]*automation{}, now: now}
	for _, rd := range g.assessed() {
		p.add(rd)
	}
	return p
}

func (p *pass) add(rd readiness) {
	h, standing := rd.node.hook, rd.standing()
	switch standing {
	case leftOut:
		return
	case stalled:
		p.clocked = append(p.clocked, clock.Hook{Name: h.Name, Trigger: rd.Config.Trigger, On: true, Blocked: true})
		return
	}
	p.given[h.Name] = true
	c := clock.Hook{Name: h.Name, Trigger: rd.Config.Trigger, On: standing == active, Keep: rd.Config.gapWindow(), Parallel: !rd.Config.Queued}
	if t := h.Trigger(); t.Stream != "" && t.Stream != theClock {
		c.Hears = t.Stream
		if standing == active {
			p.listening[t.Stream] = append(p.listening[t.Stream], rd.node)
		}
	}
	p.clocked = append(p.clocked, c)
}
