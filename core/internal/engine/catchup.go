package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/trigger"
)

const (
	// CatchUpMax is the most gaps one catch-up takes, the oldest.
	CatchUpMax = 20
	// CatchUpBatch is how many of them start together; the next batch
	// starts once they've all ended.
	CatchUpBatch = 5
)

// Backfill is the occurrences a backfill makes: its schedule's slots on the
// days From to To (local midnights), and the times At, whether its schedule
// has them or not. Zero is a catch-up of its gaps.
type Backfill struct {
	From, To time.Time
	At       []time.Time
}

// IsZero says it's no backfill: a catch-up of gaps.
func (b Backfill) IsZero() bool { return b.From.IsZero() && len(b.At) == 0 }

// ParseBackfill is the backfill of the days from to to (YYYY-MM-DD; to
// empty: from alone; both empty: none) and the times at, none after now.
func ParseBackfill(from, to string, at []string, now time.Time) (Backfill, error) {
	var b Backfill
	for _, s := range at {
		t, ok := parseLocal(s)
		if !ok {
			return b, fmt.Errorf("--at %q: use YYYY-MM-DDTHH:MM", s)
		}
		b.At = append(b.At, t)
	}
	if from == "" && to != "" {
		return b, errors.New("--to needs --from")
	}
	if from != "" {
		var err error
		if b.From, err = time.ParseInLocation("2006-01-02", from, time.Local); err != nil {
			return b, fmt.Errorf("--from %q: use YYYY-MM-DD", from)
		}
		b.To = b.From
		if to != "" {
			if b.To, err = time.ParseInLocation("2006-01-02", to, time.Local); err != nil || b.To.Before(b.From) {
				return b, fmt.Errorf("--to %q: use YYYY-MM-DD, from --from on", to)
			}
		}
	}
	if b.IsZero() {
		return b, errors.New("say which: --from (and --to), or --at")
	}
	if b.From.After(now) || slices.ContainsFunc(b.At, func(t time.Time) bool { return t.After(now) }) {
		return b, errors.New("a backfill can't be in the future")
	}
	return b, nil
}

// CatchUpPlan is what catching x up would take now, the oldest first, at
// most CatchUpMax, and how many are left beyond them: its gaps, or a
// backfill's occurrences that no success closed and aren't dismissed.
func (a *App) CatchUpPlan(x Runnable, b Backfill, now time.Time) (take []runstatus.Gap, left int, err error) {
	var gaps []runstatus.Gap
	if b.IsZero() {
		gaps, err = a.Gaps(x, now)
	} else {
		gaps, err = a.backfill(x, b, now)
	}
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

func (a *App) backfill(x Runnable, b Backfill, now time.Time) ([]runstatus.Gap, error) {
	at := slices.Clone(b.At)
	if !b.From.IsZero() {
		c, err := x.runConfig(a)
		if err != nil {
			return nil, err
		}
		sched, err := scheduler.Parse(c.Schedule)
		if c.Schedule == "" || err != nil {
			return nil, fmt.Errorf("%s has no schedule to take days of: give times with --at", x.Name())
		}
		end := b.To.AddDate(0, 0, 1).Add(-time.Nanosecond)
		if end.After(now) {
			end = now
		}
		slots, more := scheduler.Slots(sched, b.From.Add(-time.Nanosecond), end, runstatus.MaxGaps)
		if more {
			return nil, fmt.Errorf("more than %d occurrences of %s on those days: backfill fewer", runstatus.MaxGaps, x.Name())
		}
		at = append(at, slots...)
	}
	slices.SortFunc(at, time.Time.Compare)
	dismissed, err := history.Dismissed(a.Layout.Dismissed(x.Name()))
	if err != nil {
		return nil, err
	}
	return history.Open(a.Layout.History(), x.Name(), slices.CompactFunc(at, time.Time.Equal), dismissed)
}

// CatchingUp says whether a catch-up of name is running (its process
// holds its lock). It takes the lock for an instant, which a catch-up
// starting then waits for.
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
// supersede (a backfill doesn't mind), it's catching up already, or
// it couldn't run (untrusted, not ready; its watcher's problems don't
// matter: the events are kept).
func (a *App) CheckCatchUp(x Runnable, b Backfill) error {
	c, err := x.runConfig(a)
	if err != nil {
		return err
	}
	if !c.StandsAlone && b.IsZero() {
		return errSupersedes(x.Name())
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

// CatchUp runs what CatchUpPlan takes as they would have run, in
// batches of CatchUpBatch, one batch after another: each through the usual
// path (its turn, trust, the usage limit warned about), a routine as of its
// occurrence's time, a hook with the events kept. Every one is tried: one
// that fails again stays a gap. Its runs are recorded as catch-up runs,
// never as its last run. Run status shows it while it runs (catchingUp);
// `stop` ends it, and the gaps not yet run stay gaps. It ends with one
// notification. One started while another runs waits for it, then takes
// what's left.
func (a *App) CatchUp(ctx context.Context, x Runnable, b Backfill, log io.Writer) (CaughtUp, error) {
	name := x.Name()
	unlock, err := filelock.Lock(a.Layout.CatchUpLock(name), true)
	if err != nil {
		return CaughtUp{}, err
	}
	defer unlock()
	started := time.Now()
	take, _, err := a.CatchUpPlan(x, b, started)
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

	ctx, endWatch := watchStop(ctx, a.Layout.CatchUpStop(name), started)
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
					stopAll(ErrStopped)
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
