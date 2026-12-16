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
	Unmet(a *App, off bool) *problem.Problem
	problems(a *App) []problem.Problem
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

type row = struct {
	Dependency
	Off bool
}

type Dependencies []row

func (ds *Dependencies) Add(d Dependency, off bool) { *ds = append(*ds, row{d, off}) }

type node struct {
	row
	open, users []Named
}

func (ds Dependencies) walk(a *App) []node {
	var out []node
	at := map[row]int{}
	var visit func(ds Dependencies, by Named, behind bool)
	visit = func(ds Dependencies, by Named, behind bool) {
		for _, d := range ds {
			i, seen := at[d]
			if !seen {
				i, at[d] = len(out), len(out)
				out = append(out, node{row: d})
			}
			sub, isDependent := d.Dependency.(Dependent)
			who := by
			if isDependent {
				who = sub
			}
			if !slices.Contains(out[i].users, by) {
				out[i].users = append(out[i].users, by)
			}
			opened := !behind && len(out[i].open) == 0
			if !behind && !slices.Contains(out[i].open, who) {
				out[i].open = append(out[i].open, who)
			}
			if isDependent && (!seen || opened) {
				visit(sub.Dependencies(a), sub, behind || d.Unmet(a, d.Off) != nil)
			}
		}
	}
	visit(ds, nil, false)
	return out
}

func (ds Dependencies) Unmet(a *App) []problem.Problem { return unmetIn(a, ds.walk(a)) }

func (n node) unmet(a *App) *problem.Problem {
	p := n.Unmet(a, n.Off)
	if p != nil {
		p.On = n.Dependency
	}
	return p
}

func unmetIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		if p := n.unmet(a); p != nil && len(n.open) > 0 {
			out = append(out, *p)
		}
	}
	return out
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

type grower struct {
	a     *App
	nodes map[row]*problem.Node
}

func (a *App) grower() *grower { return &grower{a: a, nodes: map[row]*problem.Node{}} }

func (g *grower) node(d Dependency, off bool) *problem.Node {
	key := row{d, off}
	if n, ok := g.nodes[key]; ok {
		return n
	}
	n := &problem.Node{Thing: d}
	g.nodes[key] = n
	unmet := d.Unmet(g.a, off)
	if unmet != nil {
		unmet.On = d
		n.Problems = append(n.Problems, *unmet)
	}
	n.Problems = append(n.Problems, d.problems(g.a)...)
	if sub, ok := d.(Dependent); ok && unmet == nil {
		for _, r := range sub.Dependencies(g.a) {
			n.Below = append(n.Below, g.node(r.Dependency, r.Off))
		}
	}
	return n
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
