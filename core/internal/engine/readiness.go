package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Readiness struct {
	Config   RunConfig
	Problems []problem.Problem
	Tools    []mcp.Tool
	Warnings []string

	broken      bool
	stopping    []problem.Problem
	node        *automation
	all, action []node
}

func (rd Readiness) runs() bool { return !rd.broken && len(rd.stopping) == 0 }

func (rd Readiness) self() []problem.Problem {
	if rd.broken {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(rd.node.checks), func(p problem.Problem) bool { return !p.Setup })
}

func (rd Readiness) untrusted(a *App) []problem.Problem {
	return append(rd.self(), untrustedIn(a, rd.all)...)
}

func (rd Readiness) onlyTrust(a *App) bool {
	untrusted := rd.untrusted(a)
	if rd.broken || len(untrusted) == 0 {
		return false
	}
	return !slices.ContainsFunc(rd.stopping, func(p problem.Problem) bool {
		return !slices.ContainsFunc(untrusted, func(u problem.Problem) bool { return u.On == p.On })
	})
}

func (rd Readiness) Err() error {
	if len(rd.Problems) == 0 {
		return nil
	}
	return rd.Problems[0].Err()
}

func (a *App) Assess(x *Hook) Readiness { return a.grower().assess(x) }

func (g *grower) assess(x *Hook) Readiness {
	a := g.a
	rd := Readiness{node: &automation{x: x}}
	rd.all, rd.action = x.walk(a)
	var err error
	if rd.Config, err = a.RunConfig(x); err != nil {
		rd.broken = true
		rd.node.checks = []problem.Problem{{On: x, What: said.TextOf(err), Severity: problem.Error}}
		rd.Problems = rd.node.checks
		return rd
	}
	rd.node.checks, rd.node.below = x.problems(a, rd.action), g.nodesOf(x.Dependencies(a))
	all := problemsBelow(rd.node)
	for i := range all {
		if all[i].On == problem.Thing(rd.node) {
			all[i].On = x
		}
	}
	rd.Problems = problem.Errors(all)
	for _, p := range all {
		if p.Severity == problem.Attention {
			rd.Warnings = append(rd.Warnings, p.What.String())
		}
	}
	rd.stopping = problem.Errors(rd.node.checks)
	for _, n := range rd.all {
		if p := n.unmet(a); p != nil && (!n.untrusted(a).IsZero() || len(n.open) > 0 && n.outcome() == "") {
			rd.stopping = append(rd.stopping, *p)
		}
	}
	return rd
}

type automation struct {
	x      *Hook
	checks []problem.Problem
	below  []Node
	ran    runstatus.Entry
	at     time.Time
}

func (n *automation) Name() string { return n.x.Name() }

func (n *automation) Target() runstatus.Target {
	t := runstatus.Target{Hook: n.x.Name(), Section: n.x.Section()}
	if _, run := n.ran.RunTrouble(n.at); run != "" {
		t.Run = run
	} else if n.ran.Gaps > 0 && n.ran.OldestGap != nil {
		t.Run, t.Gaps = n.ran.OldestGap.Run, true
	}
	return t.Aimed("")
}

func (n *automation) Below() []Node { return n.below }

func (n *automation) held() bool {
	last := n.ran.LastRun
	return !n.ran.Enabled || last != nil && (last.Outcome == runstatus.OutcomeRunning || last.Outcome == runstatus.OutcomeQueued)
}

func (n *automation) Problems() []problem.Problem {
	out := slices.Clone(n.checks)
	if !n.ran.Enabled {
		return out
	}
	if what, run := n.ran.RunTrouble(n.at); !what.IsZero() {
		p := problem.Problem{What: what, Severity: problem.Error}
		if run != "" {
			p.Fix = said.T(said.Cmd("runs", "show", run))
		}
		out = append(out, p)
	}
	if e := n.ran; e.Gaps > 0 && e.OldestGap != nil {
		out = append(out, problem.Problem{What: said.T(e.Name+": ", runstatus.GapsSaid(e.Gaps, e.OldestGap.At)), Severity: problem.Attention,
			Fix: said.T(said.Cmd(Hooks.Name(), "catch-up", e.Name))})
	}
	return out
}

func (rd *Readiness) Check(ctx context.Context, a *App, x *Hook) {
	if rd.broken {
		return
	}
	from := len(rd.Problems)
	x.action.check(ctx, a, rd)
	for i := from; i < len(rd.Problems); i++ {
		rd.Problems[i].On, rd.Problems[i].Severity = x, problem.Error
	}
}

func (a *App) entryOf(x *Hook, rd Readiness, ran runstatus.Ran, now time.Time) runstatus.Entry {
	e := x.trigger.standing(a, x, rd, now).entry
	e.Ran = ran
	if c := ran.CatchingUp; c != nil && !a.CatchingUp(x.Name()) && !c.StartedAt.After(now) {
		e.CatchingUp = nil
	}
	e.Settle(now)
	rd.node.ran, rd.node.at = e, now
	judge(&e, problemsBelow(rd.node), now)
	return e
}

func judge(e *runstatus.Entry, all []problem.Problem, now time.Time) {
	if !e.Enabled {
		e.Health, e.Summary = runstatus.HealthNone, "Paused"
		return
	}
	health, calm := e.Calm(now)
	if errs := problem.Errors(all); len(errs) > 0 {
		e.Health, e.Summary = runstatus.HealthError, errs[0].What.String()
		return
	}
	if busy := e.LastRun != nil && (e.LastRun.Outcome == runstatus.OutcomeRunning || e.LastRun.Outcome == runstatus.OutcomeQueued); len(all) > 0 && !busy {
		e.Health, e.Summary = runstatus.HealthAttention, all[0].What.String()
		return
	}
	e.Health, e.Summary = health, calm.String()
}
