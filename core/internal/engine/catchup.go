package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/gaps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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

type CatchUpPlan struct {
	Take     []runstatus.Gap
	Left     int
	Backfill []time.Time
	Warning  string
}

type catchUpPlanned struct {
	Name     string
	Backfill Backfill
	Check    bool
	Now      time.Time
}

func (a *App) PlanCatchUp(name string, b Backfill, check bool, now time.Time) (CatchUpPlan, error) {
	return answered[CatchUpPlan](a, &catchUpPlanned{name, b, check, now})
}

func (q *catchUpPlanned) answer(ctx context.Context, g *graph) (any, error) {
	a := g.app
	d, err := a.readAutomation(q.Name)
	if err != nil {
		return nil, err
	}
	c, configErr := a.runConfig(d)
	var plan CatchUpPlan
	if plan.Backfill, err = backfillOccurrences(q.Name, q.Backfill, c, configErr, q.Now); err != nil {
		return nil, err
	}
	if q.Check {
		if err := g.mayCatchUp(d, c, configErr); err != nil {
			return nil, err
		}
	}
	listed, err := (&gapsAsked{Name: q.Name, Now: q.Now, Backfill: plan.Backfill}).answer(ctx, g)
	if err != nil {
		return nil, err
	}
	plan.Take = listed.([]runstatus.Gap)
	if len(plan.Take) > CatchUpMax {
		plan.Take, plan.Left = plan.Take[:CatchUpMax], len(plan.Take)-CatchUpMax
	}
	if q.Check && c.UsesModel {
		plan.Warning = g.backend().overBudget()
	}
	return plan, nil
}

func backfillOccurrences(name string, b Backfill, c RunConfig, configErr error, now time.Time) ([]time.Time, error) {
	at := slices.Clone(b.At)
	if !b.From.IsZero() {
		if configErr != nil {
			return nil, configErr
		}
		if c.Schedule == "" || c.Schedule.Check() != nil {
			return nil, fmt.Errorf("%s has no schedule to take days of: give times with --at", name)
		}
		days := occurrence.Listening{Schedule: c.Schedule, Since: b.From.Add(-time.Nanosecond)}
		for o := range days.Replay(name, occurrence.Earlier(b.To.AddDate(0, 0, 1).Add(-time.Nanosecond), now)) {
			at = append(at, o.At())
		}
	}
	if len(at) > runstatus.MaxGaps {
		return nil, fmt.Errorf("more than %d occurrences of %s: backfill fewer", runstatus.MaxGaps, name)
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

func (g *graph) mayCatchUp(d automations.Definition, c RunConfig, configErr error) error {
	name := d.Name()
	switch n, err := g.automationNamed(name); {
	case configErr != nil:
		return configErr
	case !c.StandsAlone:
		return errSupersedes(name)
	case err != nil:
		return err
	case n.gaps.CatchingUp() != nil:
		return errCatchingUp(name)
	}
	if err := g.app.checkRun(d, false); err != nil {
		return err
	}
	var stream []problem.Problem
	if on := d.On; on != nil {
		s, _ := known(g, newStream(on.Stream))
		stream = statustree.ProblemsBelow(s)
	}
	rd, err := g.assess(name)
	if err != nil {
		return err
	}
	for _, p := range rd.Problems() {
		if !slices.ContainsFunc(stream, func(s problem.Problem) bool { return s.On == p.On }) {
			return fmt.Errorf("%s can't run: %w", name, p.Err())
		}
	}
	return nil
}

const CatchUpMax = 20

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

func (c *caughtUp) changed(g *graph) []statustree.Node {
	return automationKept(g, c.Name)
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
