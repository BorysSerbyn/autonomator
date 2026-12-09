package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// CatchUpMax is the most gaps one catch-up takes, the oldest.
const CatchUpMax = 20

// Backfill is the occurrences a backfill makes: its schedule's on the
// days From to To (local midnights), and the times At, whether its schedule
// has them or not.
type Backfill struct {
	From, To time.Time
	At       []time.Time
}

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
	if b.From.IsZero() && len(b.At) == 0 {
		return b, errors.New("say which: --from (and --to), or --at")
	}
	if b.From.After(now) || slices.ContainsFunc(b.At, func(t time.Time) bool { return t.After(now) }) {
		return b, errors.New("a backfill can't be in the future")
	}
	return b, nil
}

// CatchUpPlan is what catching x up would take now, the oldest first, at
// most CatchUpMax, and how many are left beyond them: its gaps, with the
// occurrences backfill besides (a backfill not made yet).
func (a *App) CatchUpPlan(x *Hook, backfill []time.Time, now time.Time) (take []runstatus.Gap, left int, err error) {
	c, err := x.runConfig(a)
	if err != nil {
		return nil, 0, err
	}
	gaps, err := a.gapsOf(x, c, backfill, now)
	if err != nil || len(gaps) <= CatchUpMax {
		return gaps, 0, err
	}
	return gaps[:CatchUpMax], len(gaps) - CatchUpMax, nil
}

// BackfillOccurrences are the occurrences b makes of x: its schedule's on
// its days and b's times, at most runstatus.MaxGaps.
func (a *App) BackfillOccurrences(x *Hook, b Backfill, now time.Time) ([]time.Time, error) {
	at := slices.Clone(b.At)
	if !b.From.IsZero() {
		c, err := x.runConfig(a)
		if err != nil {
			return nil, err
		}
		if _, replays := x.trigger.Replay(occurrence.Routine{}, now); !replays || c.Schedule == "" || occurrence.Valid(c.Schedule) != nil {
			return nil, fmt.Errorf("%s has no schedule to take days of: give times with --at", x.Name())
		}
		days := occurrence.Routine{Schedule: c.Schedule, Since: b.From.Add(-time.Nanosecond)}
		for o := range days.Past(minTime(b.To.AddDate(0, 0, 1).Add(-time.Nanosecond), now)) {
			at = append(at, o.At)
		}
	}
	if len(at) > runstatus.MaxGaps {
		return nil, fmt.Errorf("more than %d occurrences of %s: backfill fewer", runstatus.MaxGaps, x.Name())
	}
	return at, nil
}

// AddBackfilled makes the occurrences at of x's, until each succeeds or is
// dismissed: gaps, for a catch-up to take.
func (a *App) AddBackfilled(x *Hook, at []time.Time) error {
	if len(at) == 0 {
		return nil
	}
	path := a.Layout.Backfilled(x.Name())
	had, err := history.Backfilled(path)
	if err != nil {
		return err
	}
	if err := history.SetBackfilled(path, append(had, at...)); err != nil {
		return err
	}
	syncGaps(a, x.Name(), nil)
	return nil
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

// CheckCatchUp is why x can't be caught up (or backfilled) now, before it
// starts: its runs supersede, it's catching up already, or
// it couldn't run (untrusted, not ready; its watcher's problems don't
// matter: the events are kept).
func (a *App) CheckCatchUp(x *Hook) error {
	c, err := x.runConfig(a)
	if err != nil {
		return err
	}
	if !c.StandsAlone {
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
func (a *App) UsageWarning(ctx context.Context, x *Hook, now time.Time) string {
	if c, err := x.runConfig(a); err != nil || !c.UsesModel {
		return ""
	}
	if r, err := a.Usage(ctx, now); err == nil && r.Over {
		return r.Reason
	}
	return ""
}

// CaughtUp is how a catch-up went: of the gaps it took, how many were
// caught up (Done), failed (Failed) and weren't run (Left: it was stopped;
// they stay gaps).
type CaughtUp struct {
	Taken, Done, Failed, Left int
	Stopped                   bool
}

// catchUpRun runs one gap of a catch-up (a variable for tests).
var catchUpRun = func(ctx context.Context, a *App, x *Hook, o RunOptions) error {
	_, err := a.Run(ctx, x, o)
	return err
}

// CatchUp runs what CatchUpPlan takes as they would have run, oldest
// first, one after another: each through the usual path (its turn, trust,
// the usage limit warned about), a routine as of its occurrence's time, a
// hook with the events kept. Every one is tried: one that fails stays a
// gap. Its runs are never its last run. Run status shows it while it runs
// (catchingUp); `stop` ends it, and the gaps not yet run stay gaps. It
// ends with one notification. One started while another runs waits for
// it, then takes what's left.
func (a *App) CatchUp(ctx context.Context, x *Hook, log io.Writer) (CaughtUp, error) {
	name := x.Name()
	unlock, err := filelock.Lock(a.Layout.CatchUpLock(name), true)
	if err != nil {
		return CaughtUp{}, err
	}
	defer unlock()
	started := time.Now()
	take, _, err := a.CatchUpPlan(x, nil, started)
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
	for _, g := range take {
		if ctx.Err() != nil {
			break
		}
		occ, err := a.gapOccurrence(g)
		if err == nil {
			err = catchUpRun(ctx, a, x, RunOptions{Occurrence: occ, Log: log})
		}
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			res.Done++
		} else {
			res.Failed++
			logTo(log, "%s: %s failed: %v", name, g.Occurrence, err)
		}
		res.Left--
		show()
	}
	res.Stopped = ctx.Err() != nil
	if err := a.settleBackfilled(name); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not settle backfilled occurrences:", err)
	}
	a.notifyCaughtUp(x, res, time.Now())
	return res, nil
}

// gapOccurrence is what a gap's run is for: a routine's at its time (a
// backfilled one's as a backfill), a hook's the events its record kept.
func (a *App) gapOccurrence(g runstatus.Gap) (occurrence.Occurrence, error) {
	switch g.Trigger {
	case occurrence.Backfill:
		return occurrence.New(occurrence.Backfill, g.At.Local()), nil
	case occurrence.Event:
		e, err := history.Get(a.Layout.History(), g.Run)
		if err != nil {
			return occurrence.Occurrence{}, err
		}
		if len(e.Events) == 0 {
			return occurrence.Occurrence{}, fmt.Errorf("%s: its event wasn't kept", g.Occurrence)
		}
		return hooks.Occurrence(occurrence.CatchUp, e.Events...), nil
	}
	return occurrence.New(occurrence.CatchUp, g.At.Local()), nil
}

// notifyCaughtUp is a catch-up's one notification, opening its gaps.
func (a *App) notifyCaughtUp(x *Hook, res CaughtUp, now time.Time) {
	title := fmt.Sprintf("Caught up %d of %d", res.Done, res.Taken)
	if res.Stopped {
		title = fmt.Sprintf("Stopped: caught up %d of %d, %d not run", res.Done, res.Taken, res.Left)
	}
	if res.Failed > 0 {
		title += fmt.Sprintf("; %d failed", res.Failed)
	}
	body := ""
	if gaps, err := a.Gaps(x, now); err == nil {
		body = fmt.Sprintf("%s gaps left.", runstatus.GapCount(len(gaps)))
	}
	_, err := addNotification(a.Layout, notifications.Notification{
		Kind: notifications.KindApp, Title: x.Name() + ": " + title, Body: body,
		Routine: x.Name(), Hook: x.Watcher() != "", Gaps: true,
	}, now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}
