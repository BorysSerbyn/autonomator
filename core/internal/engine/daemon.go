package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (a *App) Daemon(ctx context.Context, serve ServeMCP) error {
	ctx, done := daemonContext(ctx, a)
	defer done()
	ctx, stops := context.WithCancel(ctx)
	defer stops()
	unlock, err := lockAlone(ctx, a.Layout.DaemonLock())
	if err != nil {
		return errors.New("another " + product.Command + " daemon is already running")
	}
	defer unlock()
	logf("daemon started (config %s)", a.Layout.Config())
	asked := &daemonSocket{ready: make(chan struct{}), startedAt: time.Now()}
	stopListening, err := asked.listen(ctx, a.Layout.DaemonSocket())
	if err != nil {
		return fmt.Errorf("listening for commands: %w", err)
	}
	defer stopListening()
	if err := a.Layout.migratedByNewer(); err != nil {
		logf("daemon: %v", err)
		d := refusing(ctx, a)
		asked.daemon = d
		asked.started()
		return d.keepRefusing(ctx)
	}
	converted := a.convertsWhatWasLeft()
	live := newGraph()
	d := &daemon{live: live}
	outdated := make(chan error, 1)
	live.stopsFor = func(why error) {
		select {
		case outdated <- why:
		default:
		}
	}
	live.mcp = serve
	a.hold(live).startsFrom(converted)
	if err := live.settle(ctx); err != nil {
		logf("loading what's installed: %v", err)
	}
	if err := a.undoesHalfInstalledPages(ctx); err != nil {
		logf("undoing a page that was being installed as the daemon stopped: %v", err)
	}
	d.pl = newPipeline(ctx, a)
	live.mcpEndpoint().runsItsStreams(d.pl.runner)
	asked.daemon = d
	toRead, stopReading := context.WithCancel(ctx)
	var reading sync.WaitGroup
	defer func() {
		stopReading()
		reading.Wait()
	}()

	live.looksAround(ctx)
	takeUp := live.streamsToHandOn()
	settled := live.begins(ctx)
	reading.Go(func() { takeUp(live.sequencer.WaitsUnder()) })
	reading.Go(func() { d.hearsAll(toRead, settled) })
	_ = live.onceLooked(ctx, func(s *Sensor) bool { return s.isLocal })
	asked.started()
	select {
	case <-ctx.Done():
		shutdown(d.pl)
		live.savedAtStop()
		return nil
	case err := <-outdated:
		logf("daemon: stopping, so that it starts again and converts the data folder, or runs as the version that did: %v", err)
		stops()
		shutdown(d.pl)
		return err
	}
}

type daemon struct {
	live        *graph
	pl          *pipeline
	runsNothing bool
}

var errNoLongerRefuses = errors.New("this version can use the data folder again: stopping, so that it starts with it")

func (d *daemon) refuses() error {
	if !d.runsNothing {
		return nil
	}
	if newer := d.live.dataFolder().newer.Load(); newer != nil {
		return *newer
	}
	return errNoLongerRefuses
}

func refusing(ctx context.Context, a *App) *daemon {
	g := newGraph()
	d := &daemon{live: g, runsNothing: true}
	a.holding(g, whatRefuses)
	d.pl = newPipeline(ctx, a)
	_ = g.sequencer.OnceBuilt(ctx)
	_ = g.runStreams(ctx, d.pl.runner)
	g.clock().runsItsStreams(d.pl.runner)
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return errors.Join(n.started.holds(true), n.heardAll.holds(true)) }})
	return d
}

func (d *daemon) keepRefusing(ctx context.Context) error {
	for {
		changes := d.live.state.Changes()
		if why := d.refuses(); errors.Is(why, errNoLongerRefuses) {
			return why
		}
		select {
		case <-changes:
		case <-ctx.Done():
			return nil
		}
	}
}

func (d *daemon) readNow(ctx context.Context) error {
	return errors.Join(d.live.follows(ctx, aCheck.to(d.live.theApp())), d.live.looksAgainForCLIs(ctx))
}

func (d *daemon) hearsAll(ctx context.Context, settled func(context.Context) error) {
	d.live.usesTheLoginPath(ctx)
	if err := d.live.runStreams(ctx, d.pl.runner); err != nil {
		logf("starting the streams: %v", err)
	}
	_ = errors.Join(d.live.onceLooked(ctx, func(*Sensor) bool { return true }), settled(ctx))
	if ctx.Err() == nil {
		d.live.hasHeardAll()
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

func shutdown(pl *pipeline) {
	done := make(chan struct{})
	go func() { pl.stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		logf("runs still going after 30s end with the daemon; they'll be marked interrupted on the next start")
	}
	logf("daemon stopped")
}
