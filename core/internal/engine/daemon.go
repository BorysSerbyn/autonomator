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

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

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
		d := refusing(ctx, a, err)
		asked.daemon = d
		asked.started()
		d.keepRefusing(ctx)
		return nil
	}
	a.convertsWhatWasLeft()
	live := newGraph()
	d := &daemon{live: live}
	outdated := make(chan error, 1)
	live.stopsFor = func(newer error) {
		select {
		case outdated <- newer:
		default:
		}
	}
	server := newMCPServer(ctx, serve)
	defer server.close()
	live.mcp = server
	if err := a.hold(live).settle(ctx); err != nil {
		logf("loading what's installed: %v", err)
	}
	d.pl = newPipeline(ctx, a)
	a.recordInterrupted()
	settled := live.begins(ctx)
	if err := live.run(ctx, live.mcpEndpoint().server); err != nil {
		logf("can't serve MCP: %v", err)
	}
	d.readLocally(ctx, live.loginShell().checker, live.permissionSystem().checker)
	_ = live.run(ctx, live.loginShell().keeper)
	asked.daemon = d
	toRead, stopReading := context.WithCancel(ctx)
	var reading sync.WaitGroup
	reading.Go(func() { d.readEverything(toRead, settled) })
	defer func() {
		stopReading()
		reading.Wait()
	}()

	takeUp := live.whatWaits()
	reading.Go(func() { takeUp(d.pl.waits) })
	if err := live.runStreams(ctx, d.pl.runner); err != nil {
		logf("starting the streams: %v", err)
	}
	asked.started()
	select {
	case <-ctx.Done():
		shutdown(d.pl)
		live.savedAtStop()
		return nil
	case err := <-outdated:
		logf("daemon: stopping, so that it starts again as the version that converted it, or refuses: %v", err)
		shutdown(d.pl)
		return err
	}
}

type daemon struct {
	live    *graph
	pl      *pipeline
	refused error
}

func refusing(ctx context.Context, a *App, why error) *daemon {
	g := newGraph()
	d := &daemon{live: g, refused: why}
	a.holding(g, whatRefuses)
	if err := g.disp.OnceBuilt(ctx); err == nil {
		_ = g.run(ctx, g.dataFolder().versioner)
	}
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return errors.Join(n.started.holds(true), n.heardAll.holds(true)) }})
	return d
}

func (d *daemon) keepRefusing(ctx context.Context) {
	_ = sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		return d.live.writer.apply(&changeOf[*clockStream]{d.live.clock(), func(n *clockStream) error { return n.ticked.holds(at) }})
	})
}

func (d *daemon) readNow(ctx context.Context) error {
	return d.live.run(ctx, d.live.readingHooks()...)
}

func (d *daemon) readEverything(ctx context.Context, settled func(context.Context) error) {
	if err := errors.Join(settled(ctx), d.readNow(ctx)); ctx.Err() != nil {
		return
	} else if err != nil {
		logf("reading everything as the daemon started: %v", err)
	}
	d.live.hasHeardAll()
}

func (d *daemon) readLocally(ctx context.Context, also ...Hook) {
	for _, n := range all[*automation](d.live) {
		if n.folder() != "" {
			also = append(also, n.checker)
		}
	}
	for _, s := range all[*SignIn](d.live) {
		also = append(also, s.checker)
	}
	_ = d.live.run(ctx, append(also, d.live.backend().checker, d.live.dataFolder().checker, d.live.appUpdate().checker)...)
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
		if c := n.gaps.CatchingUp(); c != nil && c.Left == 0 {
			n.endsCatchUp()
		}
		n.settlesWhatRan()
		for _, e := range n.automator.runs.Kept() {
			run, now := e.Run, time.Now()
			if !stillOpen(run) {
				continue
			}
			if hasYetToBegin(run) && n.comesAgain(run) {
				id, _ := e.Filed()
				n.changes(func(n *automation) error { return n.automator.runs.Drop(id) })
				continue
			}
			if at, closed := n.gaps.ClosedBy(run); closed {
				run.FinishedAt, run.Outcome = &at, runstatus.OutcomeSuccess
			} else {
				run.Reason, run.ReasonSays = "interrupted: the daemon stopped during the run", said.Text{}
				if run.Outcome == runstatus.OutcomeQueued {
					run.Reason = "interrupted: the daemon stopped while the run waited for its turn"
				}
				run.FinishedAt, run.Outcome = &now, runstatus.OutcomeFailed
				logf("%s: %s", n.name, run.Reason)
			}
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

func (n *automation) comesAgain(run runstatus.Run) bool {
	def := n.runnable()
	switch {
	case occurrence.CatchesUp(run.Origin):
		return slices.ContainsFunc(n.gaps.Taken(), func(g runstatus.Gap) bool { return g.Occurrence == run.Occurrence })
	case run.Origin == occurrence.OnEvent:
		return len(n.waits.Runs()) > 0
	}
	return run.Origin == occurrence.StoredClock && run.For != nil && n.enabled() && def != nil && n.place().ComesAgain(def.Config.Schedule, *run.For)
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
