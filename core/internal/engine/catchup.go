package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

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
		for o := range days.Replay(x.Name(), occurrence.Earlier(b.To.AddDate(0, 0, 1).Add(-time.Nanosecond), now)) {
			at = append(at, o.At())
		}
	}
	if len(at) > runstatus.MaxGaps {
		return nil, fmt.Errorf("more than %d occurrences of %s: backfill fewer", runstatus.MaxGaps, x.Name())
	}
	return at, nil
}

func (a *App) requestCatchUp(name string, backfill []time.Time) error {
	x, err := a.Runnable(name)
	if err != nil {
		return err
	}
	c, err := a.RunConfig(x)
	if err != nil {
		return err
	}
	n, err := a.graph.automationNamed(name)
	if err != nil {
		return err
	}
	if n.catchingUp.Load() != nil {
		return errCatchingUp(name)
	}
	r, marks := a.graph.readingGaps(n)
	now := time.Now()
	open, err := a.readGaps(x, c, marks, backfill, now)
	if err != nil {
		return errors.Join(err, a.graph.apply(changing(func(*graph) error { n.gapsRead(r, openGaps{}); return nil })))
	}
	return a.change(&catchUpRequested{Name: name, At: now, Backfill: backfill, reading: r, gaps: openGaps{footing: gapFooting(x, c), open: open}})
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
	_, err = answered[bool](a, &catchUpAsked{x.Name()})
	return err
}

type catchUpAsked struct{ Name string }

func (q *catchUpAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	if err := a.CheckRun(x, false); err != nil {
		return nil, err
	}
	var stream []problem.Problem
	if on := x.On; on != nil {
		s, _ := known(g, &Stream{name: on.Stream})
		stream = statustree.ProblemsBelow(s)
	}
	rd, err := g.assess(x.Name())
	if err != nil {
		return nil, err
	}
	for _, p := range rd.Problems() {
		if !slices.ContainsFunc(stream, func(s problem.Problem) bool { return s.On == p.On }) {
			return nil, fmt.Errorf("%s can't run: %w", x.Name(), p.Err())
		}
	}
	return true, nil
}

func (a *App) UsageWarning(ctx context.Context, x *Automation, now time.Time) string {
	if c, err := a.RunConfig(x); err != nil || !c.UsesModel {
		return ""
	}
	if r, err := a.measuredUsage(ctx, now); err == nil && r.Over {
		return r.Reason
	}
	return ""
}

const CatchUpMax = 20

type CaughtUp struct {
	Taken, Done, Failed, Left int
	Stopped                   bool
}

func (n *automation) react(ctx context.Context, a *App) (bool, error) {
	if n.catchingUp.Load() == nil {
		return false, nil
	}
	if _, err := a.Runnable(n.name); err != nil {
		return true, errors.Join(err, a.change(&catchingUp{Name: n.name}))
	}
	n.caughtUp(ctx, a, func(ctx context.Context, g runstatus.Gap) error {
		_, err := requested[*RunResult](ctx, a, &gapRun{Name: n.name, Gap: g}, io.Discard)
		return err
	})
	return true, nil
}

func (n *automation) caughtUp(ctx context.Context, a *App, run func(ctx context.Context, g runstatus.Gap) error) CaughtUp {
	started := time.Now()
	show := func(c *runstatus.CatchingUp) {
		if err := a.change(&catchingUp{Name: n.name, CatchingUp: c}); err != nil {
			logf("%s: could not record the catch-up: %v", n.name, err)
		}
	}
	defer show(nil)
	take := n.openGaps(started)
	take = take[:min(len(take), CatchUpMax)]
	res := CaughtUp{Taken: len(take), Left: len(take)}
	progress := func() {
		show(&runstatus.CatchingUp{StartedAt: started, Done: res.Done, Failed: res.Failed, Left: res.Left})
	}
	progress()
	for _, g := range take {
		if ctx.Err() != nil {
			break
		}
		err := run(ctx, g)
		if ctx.Err() != nil {
			break
		}
		if err == nil {
			res.Done++
		} else {
			res.Failed++
			logf("%s: %s failed: %v", n.name, g.Occurrence, err)
		}
		res.Left--
		progress()
	}
	res.Stopped = ctx.Err() != nil
	n.notifyCaughtUp(a, res, time.Now())
	return res
}

func (n *automation) notifyCaughtUp(a *App, res CaughtUp, now time.Time) {
	title := fmt.Sprintf("Caught up %d of %d", res.Done, res.Taken)
	if res.Stopped {
		title = fmt.Sprintf("Stopped: caught up %d of %d, %d not run", res.Done, res.Taken, res.Left)
	}
	if res.Failed > 0 {
		title += fmt.Sprintf("; %d failed", res.Failed)
	}
	t := runstatus.Target{Hook: n.name, Gaps: true}
	if def := n.def.Load(); def != nil {
		t.Section = def.section
	}
	_, err := a.notify(notifications.Notification{
		Source: notifications.SourceSystem, Title: n.name + ": " + title, Body: runstatus.GapCount(len(n.openGaps(now))) + " gaps left.", Target: t,
	}, now)
	if err != nil {
		logf("%s: could not record a notification: %v", n.name, err)
	}
}

type gapRun struct {
	Name string
	Gap  runstatus.Gap
}

func errCatchingUp(name string) error {
	return said.Errorf("%s is catching up already (`%s` ends it)", name, said.Cmd("stop", name))
}

type catchUpRequested struct {
	Name     string
	At       time.Time
	Backfill []time.Time
	reading  *gapsReading
	gaps     openGaps
}

func (c *catchUpRequested) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	if n.catchingUp.Load() != nil {
		n.gapsRead(c.reading, openGaps{})
		return errCatchingUp(c.Name)
	}
	m := n.marked().with(gapMarks{Backfilled: c.Backfill})
	n.marks.Store(&m)
	n.gapsRead(c.reading, c.gaps)
	n.catchingUp.Store(&runstatus.CatchingUp{StartedAt: c.At})
	return nil
}

func (c *catchUpRequested) changed(g *graph) []statustree.Node { return automationChanged(g, c.Name) }

type catchingUp struct {
	Name       string
	CatchingUp *runstatus.CatchingUp
}

func (c *catchingUp) Apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err == nil {
		n.catchingUp.Store(c.CatchingUp)
	}
	return err
}

func (c *catchingUp) changed(g *graph) []statustree.Node { return automationChanged(g, c.Name) }

func automationChanged(g *graph, name string) []statustree.Node {
	if n, err := g.automationNamed(name); err == nil {
		return []statustree.Node{n}
	}
	return nil
}
