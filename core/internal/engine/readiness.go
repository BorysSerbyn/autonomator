package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

type Readiness struct {
	Config   RunConfig
	Problems []problem.Problem
	Tools    []mcp.Tool
	Warnings []string

	broken      bool
	stopping    []problem.Problem
	branch      *problem.Node
	all, action []node
}

func (rd Readiness) runs() bool { return !rd.broken && len(rd.stopping) == 0 }

func (rd Readiness) self() []problem.Problem {
	if rd.broken {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(rd.branch.Problems), func(p problem.Problem) bool { return !p.Setup })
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
	rd := Readiness{branch: &problem.Node{Thing: x}}
	rd.all, rd.action = x.walk(a)
	var err error
	if rd.Config, err = a.RunConfig(x); err != nil {
		rd.broken = true
		rd.branch.Problems = []problem.Problem{{On: x, What: said.TextOf(err), Severity: problem.Error}}
		rd.Problems = rd.branch.Problems
		return rd
	}
	rd.branch.Problems = x.problems(a, rd.action)
	for _, d := range x.Dependencies(a) {
		rd.branch.Below = append(rd.branch.Below, g.node(d.Dependency, d.Off))
	}
	all := rd.branch.All()
	rd.Problems = problem.Errors(all)
	for _, p := range all {
		if p.Severity == problem.Attention {
			rd.Warnings = append(rd.Warnings, p.What.String())
		}
	}
	rd.stopping = problem.Errors(rd.branch.Problems)
	for _, n := range rd.all {
		if p := n.unmet(a); p != nil && (!n.untrusted(a).IsZero() || len(n.open) > 0 && n.outcome() == "") {
			rd.stopping = append(rd.stopping, *p)
		}
	}
	return rd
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
