package engine

import (
	"cmp"
	"context"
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
	called() string
	describe(a *App, r *DependencyFacts)
}

type Resolvable interface {
	Dependency
	Resolve(ctx context.Context, a *App, off bool, c claim) (release func(), err error)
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

type need struct {
	edge
	users []Named
}

func (n need) Dependency() Dependency { return n.to.(object).definition() }

func needsOf(heads []edge) []need {
	var out []need
	at := map[edge]int{}
	var visit func(es []edge, by Named)
	visit = func(es []edge, by Named) {
		for _, e := range es {
			i, seen := at[e]
			if !seen {
				i, at[e] = len(out), len(out)
				out = append(out, need{edge: e})
			}
			if !slices.Contains(out[i].users, by) {
				out[i].users = append(out[i].users, by)
			}
			if l, ok := e.to.(linked); ok && !seen {
				visit(l.edges(), e.to.(object).definition().(Named))
			}
		}
	}
	visit(heads, nil)
	return out
}

func needsBelow(n Node) []need {
	if l, ok := n.(linked); ok {
		return needsOf(l.edges())
	}
	return nil
}

func unmetIn(ns []Node) []problem.Problem {
	var out []problem.Problem
	for _, n := range blockedBelow(ns) {
		out = append(out, *blocking(n))
	}
	return out
}

func blocking(n Node) *problem.Problem {
	p := problem.Blocking(n.Problems())
	if p != nil {
		p.On = n.(object).definition()
	}
	return p
}

func conflictIn(ns []need) *problem.Problem {
	for _, n := range ns {
		if !n.off && slices.ContainsFunc(ns, func(o need) bool { return o.edge == edge{n.to, true} }) {
			return &problem.Problem{What: said.T("needs the app " + n.to.Name() + " running and holds it closed: an app can't be both for one run"), Severity: problem.Error}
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

type turnStep func() (release func(), err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func objectKey(d Dependency) string { return d.called() + ":" + d.Name() }

func meet(ctx context.Context, a *App, ns []need, c claim) ([]turnStep, error) {
	if p := conflictIn(ns); p != nil {
		return nil, p.Err()
	}
	slices.SortStableFunc(ns, func(x, y need) int { return strings.Compare(x.to.Name(), y.to.Name()) })
	steps := make([]turnStep, len(ns))
	for i, n := range ns {
		steps[i] = func() (func(), error) {
			d := n.Dependency()
			if p := blocking(n.to); p != nil {
				return nil, unmetError{*p, cmp.Or(d.outcome(), runstatus.OutcomeFailed)}
			}
			if r, ok := d.(Resolvable); ok {
				return r.Resolve(ctx, a, n.off, c)
			}
			return func() {}, nil
		}
	}
	return steps, nil
}
