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
	read(a *App, off bool) state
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
				visit(sub.Dependencies(a), sub, behind || d.unmet(a) != nil)
			}
		}
	}
	visit(ds, nil, false)
	return out
}

func (ds Dependencies) Unmet(a *App) []problem.Problem { return unmetIn(a, ds.walk(a)) }

func (n node) unmet(a *App) *problem.Problem {
	p := n.row.unmet(a)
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

type state interface {
	unmet() *problem.Problem
	problems() []problem.Problem
}

func (r row) unmet(a *App) *problem.Problem { return r.read(a, r.Off).unmet() }

type Node interface {
	problem.Thing
	Problems() []problem.Problem
	Below() []Node
}

type dependencyNode struct {
	row
	st    state
	below []Node
}

func (n *dependencyNode) Problems() []problem.Problem {
	var out []problem.Problem
	if p := n.st.unmet(); p != nil {
		out = append(out, *p)
	}
	return append(out, n.st.problems()...)
}

func (n *dependencyNode) Below() []Node { return n.below }

type held interface{ held() bool }

func (n *dependencyNode) held() bool { h, ok := n.st.(held); return ok && h.held() }

type grower struct {
	a     *App
	nodes map[row]*dependencyNode
}

func (a *App) grower() *grower { return &grower{a: a, nodes: map[row]*dependencyNode{}} }

func (g *grower) node(r row) *dependencyNode {
	if n, ok := g.nodes[r]; ok {
		return n
	}
	n := &dependencyNode{row: r, st: r.read(g.a, r.Off)}
	g.nodes[r] = n
	if sub, ok := r.Dependency.(Dependent); ok {
		n.below = g.nodesOf(sub.Dependencies(g.a))
	}
	return n
}

func (g *grower) nodesOf(ds Dependencies) []Node {
	out := make([]Node, len(ds))
	for i, d := range ds {
		out[i] = g.node(d)
	}
	return out
}

func problemsBelow(top Node) []problem.Problem {
	var out []problem.Problem
	seen := map[Node]bool{}
	var visit func(n Node)
	visit = func(n Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		on := problem.Thing(n)
		d, isDependency := n.(*dependencyNode)
		if isDependency {
			on = d.Dependency
		}
		for _, p := range n.Problems() {
			p.On = on
			out = append(out, p)
		}
		if isDependency && d.st.unmet() != nil {
			return
		}
		for _, b := range n.Below() {
			visit(b)
		}
	}
	visit(top)
	return out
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
