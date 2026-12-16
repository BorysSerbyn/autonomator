package engine

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Dependency interface {
	problem.Thing
	object() object
	outcome() runstatus.Outcome
	untrusted(a *App) said.Text
	called() string
	describe(a *App, r *DependencyFacts)
	setupStep(a *App, users []DependentFacts) (SetupStepFacts, bool)
}

type Resolvable interface {
	Dependency
	Resolve(ctx context.Context, a *App, off bool, c claim) (release func(), keep *os.File, err error)
}

type Named interface{ Named() said.Text }

type Dependent interface {
	Named
	Dependencies(a *App) Dependencies
}

func who(d Named) said.Text {
	if d == nil {
		return said.T("it")
	}
	return d.Named()
}

type row struct {
	Dependency
	Off bool
}

type Dependencies []row

func (ds *Dependencies) Add(d Dependency, off bool) { *ds = append(*ds, row{d, off}) }

type node struct {
	row
	users []Named
}

func (ds Dependencies) walk(a *App) []node {
	var out []node
	at := map[row]int{}
	var visit func(ds Dependencies, by Named)
	visit = func(ds Dependencies, by Named) {
		for _, d := range ds {
			i, seen := at[d]
			if !seen {
				i, at[d] = len(out), len(out)
				out = append(out, node{row: d})
			}
			if !slices.Contains(out[i].users, by) {
				out[i].users = append(out[i].users, by)
			}
			if sub, ok := d.Dependency.(Dependent); ok && !seen {
				visit(sub.Dependencies(a), sub)
			}
		}
	}
	visit(ds, nil)
	return out
}

func (ds Dependencies) Unmet(a *App) []problem.Problem { return a.graph().unmet(ds) }

func (g *graph) unmet(ds Dependencies) []problem.Problem {
	var out []problem.Problem
	seen := map[Node]bool{}
	var visit func(ns []Node)
	visit = func(ns []Node) {
		for _, n := range ns {
			if seen[n] {
				continue
			}
			seen[n] = true
			if p := problem.Blocking(n.Problems()); p != nil {
				p.On = n.(object).definition()
				out = append(out, *p)
				continue
			}
			visit(n.Below())
		}
	}
	visit(g.nodes(ds))
	return out
}

func (n node) unmet(a *App) *problem.Problem {
	p := n.row.unmet(a)
	if p != nil {
		p.On = n.Dependency
	}
	return p
}

func (r row) unmet(a *App) *problem.Problem {
	return problem.Blocking(a.graph().object(r.Dependency).Problems())
}

func untrustedIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		if n.untrusted(a).IsZero() || slices.ContainsFunc(out, func(o problem.Problem) bool { return o.On == n.Dependency }) {
			continue
		}
		if p := n.unmet(a); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func conflictIn(ns []node) *problem.Problem {
	for _, n := range ns {
		if !n.Off && slices.ContainsFunc(ns, func(o node) bool { return o.row == row{n.Dependency, true} }) {
			return &problem.Problem{What: said.T("needs the app " + n.Name() + " running and holds it closed: an app can't be both for one run"), Severity: problem.Error}
		}
	}
	return nil
}

type unmetError struct {
	problem.Problem
	outcome runstatus.Outcome
}

func (e unmetError) Error() string { return e.Err().Error() }

type claim struct {
	by    string
	holds bool
}

var turnPoll = 500 * time.Millisecond

type turnStep func() (release func(), inherit *os.File, err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func (ds Dependencies) meet(ctx context.Context, a *App, c claim) ([]turnStep, error) {
	ns := ds.walk(a)
	if p := conflictIn(ns); p != nil {
		return nil, p.Err()
	}
	slices.SortStableFunc(ns, func(x, y node) int { return strings.Compare(x.Name(), y.Name()) })
	steps := make([]turnStep, len(ns))
	for i, n := range ns {
		steps[i] = func() (func(), *os.File, error) {
			if p := n.unmet(a); p != nil {
				return nil, nil, unmetError{*p, cmp.Or(n.outcome(), runstatus.OutcomeFailed)}
			}
			if r, ok := n.Dependency.(Resolvable); ok {
				return r.Resolve(ctx, a, n.Off, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps, nil
}
