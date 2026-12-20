package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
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
	n, err := a.graph.automationNamed(name)
	if err != nil {
		return err
	}
	if n.gaps.CatchingUp() != nil {
		return errCatchingUp(name)
	}
	opened, err := a.backfillGaps(name, backfill)
	if err != nil {
		return err
	}
	return a.change(&catchUpRequested{Name: name, At: time.Now(), Backfill: opened})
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
	a := g.app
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

func (p *pipeline) catchUp(ctx context.Context) {
	for _, n := range installed[*automation](p.a.graph) {
		if n.gaps.CatchingUp() == nil || !p.catching(n.name) {
			continue
		}
		if !p.offerGap(ctx, n) {
			p.caughtUpOne(n.name)
		}
	}
}

func (p *pipeline) catching(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inCatchUp[name] {
		return false
	}
	p.inCatchUp[name] = true
	return true
}

func (p *pipeline) caughtUpOne(name string) {
	p.mu.Lock()
	delete(p.inCatchUp, name)
	p.mu.Unlock()
	p.wake.poke()
}

func (p *pipeline) offerGap(ctx context.Context, n *automation) bool {
	g := p.a.graph
	take, act := n.gaps.Taken(), n.action.Load()
	if len(take) == 0 || act == nil {
		if err := g.loop.apply(&caughtUp{Name: n.name}); err != nil {
			logf("%s: could not record the catch-up's end: %v", n.name, err)
		}
		return false
	}
	gap := take[0]
	occ, err := act.x.trigger.recall(g.app, n.name, gap)
	if err != nil {
		logf("%s: %s failed: %v", n.name, gap.Occurrence, err)
		now := time.Now()
		run := taskOutcome(now, now, err)
		run.Hook, run.Origin, run.Occurrence, run.For = n.name, occurrence.CatchUp, gap.Occurrence, &gap.At
		fileRun(g.app, history.Entry{Run: run})
		return false
	}
	p.disp.Submit(ctx, dispatch.Due{Occurrence: occ, Staleness: dispatch.NeverStale, Parallel: !act.c.Queued})
	return true
}

func errCatchingUp(name string) error {
	return said.Errorf("%s is catching up already (`%s` ends it)", name, said.Cmd("stop", name))
}

type catchUpRequested struct {
	Name     string
	At       time.Time
	Backfill []gaps.Entry
}

func (c *catchUpRequested) apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	if n.gaps.CatchingUp() != nil {
		return errCatchingUp(c.Name)
	}
	var errs []error
	for _, e := range c.Backfill {
		errs = append(errs, n.gaps.Opened(e))
	}
	var take []string
	for _, g := range n.openGaps(c.At) {
		take = append(take, g.Occurrence)
	}
	return errors.Join(append(errs, n.gaps.Take(take[:min(len(take), CatchUpMax)], c.At))...)
}

func (c *catchUpRequested) changed(g *graph) []statustree.Node {
	if n, err := g.automationNamed(c.Name); err == nil {
		return []statustree.Node{n}
	}
	return nil
}

type caughtUp struct {
	Name    string
	Stopped bool
}

func (c *caughtUp) apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	if was := n.gaps.CatchingUp(); was != nil {
		n.caughtUp.Store(&runstatus.CaughtUp{CatchingUp: *was, Stopped: c.Stopped})
	}
	return n.gaps.CaughtUp()
}
