package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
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

const HeartbeatTTL = 2 * clock.TickInterval

func (a *App) Daemon(ctx context.Context, serve ...ServeMCP) error {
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
	if a.graph == nil {
		a.graph = newGraph()
	}
	live := a.graph.readSaved(a)
	if err := live.reload(); err != nil {
		logf("loading what's installed: %v", err)
	}
	ctx, stopServing := context.WithCancel(ctx)
	defer live.serveMCP(ctx, serve)()
	defer stopServing()
	d := &daemon{live: live, judged: newJudging(live, asked.ready)}
	live.sensing(a.Layout, d.judged.changes).reporting(d.judged.statusLines).telling(d.judged.appEventLines)
	a.recordInterrupted()

	d.pl = newPipeline(ctx, a)
	live.loop.onEachChange(func(changed []string, same bool) func(context.Context) error {
		if !same {
			if _, err := d.judged.judge(); err != nil {
				logf("run status: %v", err)
			}
			d.pl.wake.poke()
		}
		return d.pl.heardChanges(ctx, changed)
	}, func(ctx context.Context) error {
		_, err := d.changed(ctx)
		return err
	}, d.act)
	d.readLocally(ctx, readingLoginPath, checkingPermissions)
	asked.daemon = d
	go d.readEverything(ctx)

	heartbeat := time.NewTicker(clock.TickInterval)
	defer heartbeat.Stop()
	var planned *pass
	replan := true
	for {
		if err := a.Layout.migratedByNewer(); err != nil {
			logf("daemon: stopping, so that it starts again as the version that converted it, or refuses: %v", err)
			shutdown(d.pl)
			return err
		}
		planned = d.tick(ctx, planned, replan)
		replan = true
		asked.started()
		select {
		case <-ctx.Done():
			shutdown(d.pl)
			return nil
		case <-heartbeat.C:
			replan = false
		case <-d.pl.wake.c:
		}
	}
}

type daemon struct {
	live    *graph
	judged  *judging
	pl      *pipeline
	refused error
}

func refusing(a *App, why error, ready <-chan struct{}) *daemon {
	g := newGraph()
	g.app = a
	g.hold(&appNode{})
	g.hold(&dataFolder{refused: why})
	return &daemon{live: g, judged: newJudging(g, ready), refused: why}
}

func (d *daemon) keepRefusing(ctx context.Context) {
	for {
		if _, err := d.judged.ticked(time.Now()); err != nil {
			logf("run status: %v", err)
		}
		if !sysenv.Wait(ctx, clock.TickInterval) {
			return
		}
	}
}

func (d *daemon) changed(ctx context.Context) (*runstatus.Status, error) {
	g := d.live
	read := errors.Join(d.pl.runNowAndWait(ctx, g.hook(noticingFiles)), d.pl.runNowAndWait(ctx, g.hook(holdingFiles)))
	d.readLocally(ctx)
	d.pl.wake.poke()
	if _, err := g.app.definitions(); err != nil {
		return nil, err
	}
	if read != nil {
		return nil, read
	}
	return d.judged.judge()
}

func (d *daemon) readEverything(ctx context.Context) {
	if err := d.pl.runNowAndWait(ctx, d.live.sensorHooks()...); ctx.Err() != nil {
		return
	} else if err != nil {
		logf("reading everything as the daemon started: %v", err)
	}
	d.live.sensed.Store(true)
	if _, err := d.judged.judge(); err != nil {
		logf("run status: %v", err)
	}
}

func (d *daemon) readLocally(ctx context.Context, also ...string) {
	var hooks []*Hook
	for _, name := range append([]string{checkingSignIns, checkingBackend, checkingDataFolder, readingUpdate}, also...) {
		hooks = append(hooks, d.live.hook(name))
	}
	_ = d.pl.runNowAndWait(ctx, hooks...)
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
	for _, n := range installed[*automation](a.graph) {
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
			run.Occurrence = occurrence.Key(time.Time{})
			if run.For != nil {
				run.Occurrence = occurrence.Key(*run.For)
			}
			fileRun(a, history.Entry{Run: run})
		}
	}
}

func (d *daemon) tick(ctx context.Context, p *pass, replan bool) *pass {
	heartbeat := !replan || p == nil
	if replan || p == nil {
		p = d.live.plan(time.Now())
		d.pl.sync(ctx, p.app, p)
	}
	p.app, p.now = d.live.app, time.Now()
	d.pl.tick(ctx, p)
	if !heartbeat {
		return p
	}
	if _, err := d.judged.ticked(p.now); err != nil {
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
	on, ok := rd.given()
	if !ok {
		return
	}
	h := rd.node.hook
	p.given[h.Name] = true
	c := clock.Hook{Name: h.Name, Trigger: rd.Config.Trigger, On: on, Keep: rd.Config.gapWindow(), Parallel: !rd.Config.Queued}
	if t := h.Trigger(); t.Stream != "" && t.Stream != theClock {
		c.Hears = t.Stream
		if rd.listens() {
			p.listening[t.Stream] = append(p.listening[t.Stream], rd.node)
		}
	}
	p.clocked = append(p.clocked, c)
}

var owned sync.Map

func (a *App) OwnState() {
	if a.graph != nil {
		return
	}
	if g, ok := owned.Load(a.Layout.Data()); ok {
		a.graph = g.(*graph)
		_ = a.graph.reload()
		return
	}
	g := newGraph().readSaved(a)
	g.loop.rereads, g.loop.afterChange = g.reload, g.runHere
	_ = g.reload()
	a.graph = g
	owned.Store(a.Layout.Data(), g)
}

func (g *graph) runHere(changed []string, _ bool) func(context.Context) error {
	if slices.Contains(changed, g.top().Key()) {
		_ = g.holdAgain()
	}
	if slices.Contains(changed, g.keychain().Key()) {
		_ = g.keychain().keepInLine(g)
	}
	return nil
}
