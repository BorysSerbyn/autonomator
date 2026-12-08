package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trigger"
)

const (
	// CatchUpMax is the most gaps one catch-up takes, the oldest.
	CatchUpMax = 20
	// CatchUpBatch is how many of them start together; the next batch
	// starts once they've all ended.
	CatchUpBatch = 5
)

// CatchUpPlan is what catching x up would take now: its oldest gaps, at
// most CatchUpMax, and how many are left beyond them.
func (a *App) CatchUpPlan(x Runnable, now time.Time) (take []runstatus.Gap, left int, err error) {
	gaps, err := a.Gaps(x, now)
	if err != nil {
		return nil, 0, err
	}
	if len(gaps) > CatchUpMax {
		return gaps[:CatchUpMax], len(gaps) - CatchUpMax, nil
	}
	if gaps == nil {
		gaps = []runstatus.Gap{}
	}
	return gaps, 0, nil
}

// CatchingUp says whether a catch-up of name is running (its process
// holds its lock).
func (a *App) CatchingUp(name string) bool {
	if _, err := os.Stat(a.Layout.CatchUpLock(name)); err != nil {
		return false
	}
	unlock, err := filelock.Lock(a.Layout.CatchUpLock(name), false)
	if err != nil {
		return errors.Is(err, filelock.ErrHeld)
	}
	unlock()
	return false
}

// CheckCatchUp is why x can't be caught up now, before it starts: its runs
// supersede, it's catching up already, or it couldn't run (untrusted, not
// ready; its watcher's problems don't matter: the events are kept).
func (a *App) CheckCatchUp(x Runnable) error {
	c, err := x.runConfig(a)
	if err != nil {
		return err
	}
	if !c.StandsAlone {
		return fmt.Errorf("%s has no gaps to catch up: each of its runs replaces the last (each-run %s)", x.Name(), settings.EachRunSupersedes)
	}
	if a.CatchingUp(x.Name()) {
		return fmt.Errorf("%s is catching up already (`%s stop %s` ends it)", x.Name(), product.Command, x.Name())
	}
	if err := a.CheckRun(x, false); err != nil {
		return err
	}
	for _, p := range a.Assess(x).All() {
		if p.Watcher == "" {
			return fmt.Errorf("%s can't run: %w", x.Name(), p.Err())
		}
	}
	return nil
}

// UsageWarning is why x's runs are over the usage limit now ("" when they
// aren't, or it uses no model): a catch-up isn't held back, but says so.
func (a *App) UsageWarning(ctx context.Context, x Runnable, now time.Time) string {
	if c, err := x.runConfig(a); err != nil || !c.UsesModel {
		return ""
	}
	if r, err := a.Usage(ctx, now); err == nil && r.Over {
		return r.Reason
	}
	return ""
}

// CaughtUp is how a catch-up went: of the gaps it took, how many were
// caught up (Done), failed again (Failed) and weren't run (Left: it was
// stopped; they stay gaps).
type CaughtUp struct {
	Taken, Done, Failed, Left int
	Stopped                   bool
}

// catchUpRun runs one gap of a catch-up (a variable for tests).
var catchUpRun = func(ctx context.Context, a *App, x Runnable, o RunOptions) error {
	_, err := a.Run(ctx, x, o)
	return err
}

// CatchUp runs x's oldest gaps (CatchUpPlan's) as they would have run, in
// batches of CatchUpBatch, one batch after another: each through the usual
// path (its turn, trust, the usage limit warned about), a routine as of its
// occurrence's time, a hook with the events kept. Every one is tried: one
// that fails again stays a gap. Its runs are recorded as catch-up runs,
// never as its last run. Run status shows it while it runs (catchingUp);
// `stop` ends it, and the gaps not yet run stay gaps. It ends with one
// notification.
func (a *App) CatchUp(ctx context.Context, x Runnable, log io.Writer) (CaughtUp, error) {
	name := x.Name()
	unlock, err := filelock.Lock(a.Layout.CatchUpLock(name), false)
	if errors.Is(err, filelock.ErrHeld) {
		return CaughtUp{}, fmt.Errorf("%s is catching up already", name)
	} else if err != nil {
		return CaughtUp{}, err
	}
	defer unlock()
	started := time.Now()
	take, _, err := a.CatchUpPlan(x, started)
	if err != nil {
		return CaughtUp{}, err
	}
	res := CaughtUp{Taken: len(take), Left: len(take)}
	path := a.Layout.RunStatus()
	show := func() {
		c := &runstatus.CatchingUp{StartedAt: started, Done: res.Done, Failed: res.Failed, Left: res.Left}
		if err := runstatus.SetCatchingUp(path, name, c, time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record the catch-up:", err)
		}
	}
	show()
	defer func() { _ = runstatus.SetCatchingUp(path, name, nil, time.Now()) }()

	ctx, endWatch := watchStop(ctx, a.Layout.StopRequest(name), started)
	defer endWatch()
	ctx, stopAll := context.WithCancelCause(ctx)
	defer stopAll(nil)
	_, hook := AsHook(x)
	var mu sync.Mutex
	for i := 0; i < len(take) && ctx.Err() == nil; i += CatchUpBatch {
		var wg sync.WaitGroup
		for _, g := range take[i:min(i+CatchUpBatch, len(take))] {
			wg.Add(1)
			go func() {
				defer wg.Done()
				occ, err := a.gapOccurrence(hook, g)
				if err == nil {
					err = catchUpRun(ctx, a, x, RunOptions{Occurrence: occ, CatchUp: true, Log: log})
				}
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					res.Done++
				case errors.Is(err, ErrStopped), ctx.Err() != nil:
					stopAll(ErrStopped) // the rest aren't run
					return
				default:
					res.Failed++
					logTo(log, "%s: %s failed again: %v", name, g.Occurrence, err)
				}
				res.Left--
				show()
			}()
		}
		wg.Wait()
	}
	res.Stopped = ctx.Err() != nil
	a.notifyCaughtUp(x, hook, res, time.Now())
	return res, nil
}

// gapOccurrence is what a gap's run is for: a routine's at its
// occurrence's time (as a run as of a time is), a hook's the events its
// record kept.
func (a *App) gapOccurrence(hook bool, g runstatus.Gap) (trigger.Occurrence, error) {
	if !hook {
		return trigger.New(trigger.Backfill, g.At.Local()), nil
	}
	e, err := history.Get(a.Layout.History(), g.Run)
	if err != nil {
		return trigger.Occurrence{}, err
	}
	if len(e.Events) == 0 {
		return trigger.Occurrence{}, fmt.Errorf("%s: its event wasn't kept", g.Occurrence)
	}
	return EventOccurrence(trigger.Event, e.Events...), nil
}

// notifyCaughtUp is a catch-up's one notification, opening its gaps.
func (a *App) notifyCaughtUp(x Runnable, hook bool, res CaughtUp, now time.Time) {
	title := fmt.Sprintf("Caught up %d of %d", res.Done, res.Taken)
	if res.Failed > 0 {
		title += fmt.Sprintf("; %d failed again", res.Failed)
	}
	body := ""
	if res.Stopped {
		body = fmt.Sprintf("Stopped: %d not run. ", res.Left)
	}
	if gaps, err := a.Gaps(x, now); err == nil {
		body += fmt.Sprintf("%s gaps left.", runstatus.GapCount(len(gaps)))
	}
	_, err := addNotification(a.Layout, notifications.Notification{
		Kind: notifications.KindApp, Title: x.Name() + ": " + title, Body: body,
		Routine: x.Name(), Hook: hook, Gaps: true,
	}, now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}
