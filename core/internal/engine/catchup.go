package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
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

func (a *App) CatchUpPlan(x *Automation, backfill []time.Time, now time.Time) (take []runstatus.Gap, left int, err error) {
	listed, err := answered[[]runstatus.Gap](a, &gapsAsked{Name: x.Name(), Now: now, Backfill: backfill})
	if err != nil || len(listed) <= CatchUpMax {
		return listed, 0, err
	}
	return listed[:CatchUpMax], len(listed) - CatchUpMax, nil
}

func (a *App) BackfillOccurrences(x *Automation, b Backfill, now time.Time) ([]time.Time, error) {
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

func (a *App) addBackfilled(x *Automation, at []time.Time) error {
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
	return a.findGaps(x, true, time.Now())
}

func (a *App) CheckCatchUp(x *Automation) error {
	c, err := a.RunConfig(x)
	if err != nil {
		return err
	}
	if !c.StandsAlone {
		return errSupersedes(x.Name())
	}
	if f, err := a.RunFacts(); err != nil || f.Ran(x.Name()).CatchingUp != nil {
		return cmp.Or(err, errCatchingUp(x.Name()))
	}
	if err := a.CheckRun(x, false); err != nil {
		return err
	}
	_, err = answered[bool](a, &catchUpAsked{x.Name()})
	return err
}

type catchUpAsked struct{ Name string }

func (q *catchUpAsked) answer(_ context.Context, g *graph) (any, error) {
	x, err := g.current().Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	var stream []problem.Problem
	if on := x.On(); on != nil {
		stream = problemsBelow(g.object(Stream{on.Stream}))
	}
	for _, p := range g.assess(x).Problems {
		if !slices.ContainsFunc(stream, func(s problem.Problem) bool { return s.On == p.On }) {
			return nil, fmt.Errorf("%s can't run: %w", x.Name(), p.Err())
		}
	}
	return true, nil
}

func errCatchingUp(name string) error {
	return said.Errorf("%s is catching up already (`%s` ends it)", name, said.Cmd("stop", name))
}

func (a *App) UsageWarning(ctx context.Context, x *Automation, now time.Time) string {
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

func (a *App) CatchUp(ctx context.Context, x *Automation, run func(ctx context.Context, occ occurrence.Actual) error) (CaughtUp, error) {
	name := x.Name()
	started := time.Now()
	take, _, err := a.CatchUpPlan(x, nil, started)
	if err != nil {
		return CaughtUp{}, err
	}
	res := CaughtUp{Taken: len(take), Left: len(take)}
	show := func(c *runstatus.CatchingUp) {
		if err := a.change(&catchingUp{Name: name, CatchingUp: c}); err != nil {
			logf("%s: could not record the catch-up: %v", name, err)
		}
	}
	progress := func() {
		show(&runstatus.CatchingUp{StartedAt: started, Done: res.Done, Failed: res.Failed, Left: res.Left})
	}
	progress()
	defer show(nil)
	for _, g := range take {
		if ctx.Err() != nil {
			break
		}
		occ, err := x.trigger.recall(a, name, g)
		if err == nil {
			err = run(ctx, occ)
		}
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			res.Done++
		} else {
			res.Failed++
			logf("%s: %s failed: %v", name, g.Occurrence, err)
		}
		res.Left--
		progress()
	}
	res.Stopped = ctx.Err() != nil
	n, err := a.held().automationNamed(name)
	if err == nil {
		err = a.settleBackfilled(x, n.gapClosed)
	}
	if err != nil {
		logf("%s: could not settle backfilled occurrences: %v", name, err)
	}
	a.notifyCaughtUp(x, res, time.Now())
	return res, nil
}

func (a *App) notifyCaughtUp(x *Automation, res CaughtUp, now time.Time) {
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
	_, err := a.notify(notifications.Notification{
		Source: notifications.SourceSystem, Title: x.Name() + ": " + title, Body: body,
		Target: runstatus.Target{Hook: x.Name(), Section: x.Section(), Gaps: true},
	}, 0, time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}
