package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	live.mcpEndpoint().servesEarly(d.pl.runner)
	asked.daemon = d
	toRead, stopReading := context.WithCancel(ctx)
	var reading sync.WaitGroup
	defer func() {
		stopReading()
		reading.Wait()
	}()

	readLocally := live.asksFor(ctx, d.whatsLocal()...)
	takeUp := live.streamsToHandOn()
	settled := live.begins(ctx)
	reading.Go(func() { takeUp(d.pl.waits) })
	reading.Go(func() { d.hearsAll(toRead, d.readsAndStreamsWithTheLoginPath(toRead), settled) })
	_ = readLocally(ctx)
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
	if err := g.sequencer.OnceBuilt(ctx); err == nil {
		_ = d.readsWhichVersion(ctx)
	}
	_ = g.writer.apply(&changeOf[*appNode]{g.theApp(), func(n *appNode) error { return errors.Join(n.started.holds(true), n.heardAll.holds(true)) }})
	return d
}

func (d *daemon) readsWhichVersion(ctx context.Context) error {
	return d.live.run(ctx, d.live.dataFolder().versioner)
}

func (d *daemon) keepRefusing(ctx context.Context) error {
	return sysenv.Every(ctx, occurrence.TickEvery, func(at time.Time) error {
		if err := d.readsWhichVersion(ctx); err != nil {
			logf("reading which version converted the data folder: %v", err)
		}
		if why := d.refuses(); errors.Is(why, errNoLongerRefuses) {
			return why
		}
		return d.live.writer.apply(&changeOf[*clockStream]{d.live.clock(), func(n *clockStream) error { return n.ticked.holds(timeRead{at: at}) }})
	})
}

func (d *daemon) readNow(ctx context.Context) error {
	return errors.Join(d.live.run(ctx, d.live.readingHooks()...), d.live.looksAgainForCLIs(ctx))
}

func (d *daemon) readsAndStreamsWithTheLoginPath(ctx context.Context) (read func(context.Context) error) {
	d.live.usesTheLoginPath(ctx)
	read = d.live.asksFor(ctx, d.live.readingHooks()...)
	if err := d.live.runStreams(ctx, d.pl.runner); err != nil {
		logf("starting the streams: %v", err)
	}
	return read
}

func (d *daemon) hearsAll(ctx context.Context, read, settled func(context.Context) error) {
	if err := errors.Join(read(ctx), settled(ctx)); ctx.Err() != nil {
		return
	} else if err != nil {
		logf("reading everything as the daemon started: %v", err)
	}
	d.live.hasHeardAll()
}

func (d *daemon) whatsLocal() (checks []Hook) {
	for n := range all[*automation](d.live) {
		if n.folder() != "" {
			checks = append(checks, n.checker)
		}
	}
	for s := range all[*SignIn](d.live) {
		checks = append(checks, s.checker)
	}
	for n := range d.live.providersSetUp() {
		if n.enabled() {
			checks = append(checks, n.checker)
		}
	}
	return append(checks, d.live.permissionSystem().checker, d.live.dataFolder().checker, d.live.appUpdate().checker)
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
