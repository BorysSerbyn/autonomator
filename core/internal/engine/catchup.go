package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const CatchUpMax = 20

type Backfill struct {
	From, To time.Time
	At       []time.Time
}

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

func (a *App) CatchUpPlan(x *Hook, backfill []time.Time, now time.Time) (take []runstatus.Gap, left int, err error) {
	c, err := a.RunConfig(x)
	if err != nil {
		return nil, 0, err
	}
	gaps, err := a.gapsOf(x, c, backfill, now)
	if err != nil || len(gaps) <= CatchUpMax {
		return gaps, 0, err
	}
	return gaps[:CatchUpMax], len(gaps) - CatchUpMax, nil
}

func (a *App) BackfillOccurrences(x *Hook, b Backfill, now time.Time) ([]time.Time, error) {
	at := slices.Clone(b.At)
	if !b.From.IsZero() {
		c, err := a.RunConfig(x)
		if err != nil {
			return nil, err
		}
		if c.Schedule == "" || c.Schedule.Check() != nil {
			return nil, fmt.Errorf("%s has no schedule to take days of: give times with --at", x.Name())
		}
		days := occurrence.Listening{Schedule: c.Schedule, Since: b.From.Add(-time.Nanosecond)}
		for o := range days.Replay(x.Name(), minTime(b.To.AddDate(0, 0, 1).Add(-time.Nanosecond), now)) {
			at = append(at, o.At())
		}
	}
	if len(at) > runstatus.MaxGaps {
		return nil, fmt.Errorf("more than %d occurrences of %s: backfill fewer", runstatus.MaxGaps, x.Name())
	}
	return at, nil
}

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
	syncGaps(a, x, nil)
	return nil
}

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

const stopWait = time.Minute

func (a *App) Stop(ctx context.Context, name string) (runstatus.Outcome, string, error) {
	asked := time.Now()
	stopping := func() bool { return a.inProgressBy(name, asked) }
	catchUp := !stopping() && a.CatchingUp(name)
	if catchUp {
		stopping = func() bool { return a.CatchingUp(name) }
	} else if !stopping() {
		return "", "", fmt.Errorf("%s isn't running", name)
	}
	if err := a.RequestStop(name, catchUp); err != nil {
		return "", "", err
	}
	deadline := time.Now().Add(stopWait + a.stopGrace(name))
	for stopping() {
		if time.Now().After(deadline) {
			return "", "", errors.New("asked the run to stop, but it hasn't ended; if its process is gone, the scheduler marks it interrupted")
		}
		select {
		case <-ctx.Done():
			return "", "", ctx.Err()
		case <-time.After(stopPoll / 4):
		}
	}
	if catchUp {
		return runstatus.OutcomeStopped, "its catch-up stopped; the gaps it didn't run stay gaps", nil
	}
	if run := a.lastRun(name); run != nil && begunBy(run, asked) {
		return run.Outcome, run.Reason, nil
	}
	return runstatus.OutcomeStopped, "", nil
}

func (a *App) stopGrace(name string) time.Duration {
	if x, err := a.Runnable(name); err == nil {
		return x.action.stopGrace()
	}
	return 0
}

func (a *App) CheckCatchUp(x *Hook) error {
	c, err := a.RunConfig(x)
	if err != nil {
		return err
	}
	if !c.StandsAlone {
		return errSupersedes(x.Name())
	}
	if a.CatchingUp(x.Name()) {
		return said.Errorf("%s is catching up already (`%s` ends it)", x.Name(), said.Cmd("stop", x.Name()))
	}
	if err := a.CheckRun(x, false); err != nil {
		return err
	}
	rd := a.Assess(x)
	var stream []problem.Problem
	if on := x.On(); on != nil {
		if n := rd.branch.Find(Stream{on.Stream}); n != nil {
			stream = n.All()
		}
	}
	for _, p := range rd.Problems {
		if !slices.ContainsFunc(stream, func(s problem.Problem) bool { return s.On == p.On }) {
			return fmt.Errorf("%s can't run: %w", x.Name(), p.Err())
		}
	}
	return nil
}

func (a *App) UsageWarning(ctx context.Context, x *Hook, now time.Time) string {
	if c, err := a.RunConfig(x); err != nil || !c.UsesModel {
		return ""
	}
	if r, err := a.Usage(ctx, now); err == nil && r.Over {
		return r.Reason
	}
	return ""
}

type CaughtUp struct {
	Taken, Done, Failed, Left int
	Stopped                   bool
}

var catchUpRun = func(ctx context.Context, a *App, x *Hook, o RunOptions) error {
	_, err := a.Run(ctx, x, o)
	return err
}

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
	show := func(c *runstatus.CatchingUp) {
		if err := runstatus.SetCatchingUp(a.Layout.RunFacts(), name, c); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record the catch-up:", err)
		}
		if err := a.WriteStatus(time.Now()); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not record run status:", err)
		}
	}
	progress := func() {
		show(&runstatus.CatchingUp{StartedAt: started, Done: res.Done, Failed: res.Failed, Left: res.Left})
	}
	progress()
	defer show(nil)

	ctx, endWatch := watchStop(ctx, a.Layout.CatchUpStop(name), started)
	defer endWatch()
	for _, g := range take {
		if ctx.Err() != nil {
			break
		}
		occ, err := x.trigger.recall(a, name, g)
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
		progress()
	}
	res.Stopped = ctx.Err() != nil
	if err := a.settleBackfilled(name); err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not settle backfilled occurrences:", err)
	}
	a.notifyCaughtUp(x, res, time.Now())
	return res, nil
}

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
		Source: notifications.SourceSystem, Title: x.Name() + ": " + title, Body: body,
		Target: runstatus.Target{Hook: x.Name(), Section: x.Section(), Gaps: true},
	}, time.Now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}
