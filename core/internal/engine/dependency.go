package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Dependency interface {
	Name() string
	Unmet(a *App, off bool) *problem.Problem
}

type Resolvable interface {
	Dependency
	Resolve(ctx context.Context, a *App, off bool, c claim) (release func(), keep *os.File, err error)
}

type Dependent interface {
	problem.Named
	Dependencies(a *App) Dependencies
}

type row = struct {
	Dependency
	Off bool
}

type Dependencies []row

func (ds *Dependencies) Add(d Dependency, off bool) { *ds = append(*ds, row{d, off}) }

type node struct {
	row
	by, open []problem.Named
}

func (ds Dependencies) walk(a *App) []node {
	var out []node
	at := map[row]int{}
	var visit func(ds Dependencies, by problem.Named, behind bool)
	visit = func(ds Dependencies, by problem.Named, behind bool) {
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
			if !slices.Contains(out[i].by, who) {
				out[i].by = append(out[i].by, who)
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

type tryable interface{ outcome() runstatus.Outcome }

type trustable interface {
	untrusted(a *App) (why string, err error)
}

func blocking(p problem.Problem) bool {
	_, tries := p.About.(tryable)
	return !tries
}

func outcomeOf(p problem.Problem) runstatus.Outcome {
	if t, ok := p.About.(tryable); ok {
		return t.outcome()
	}
	return runstatus.OutcomeFailed
}

func (n node) unmet(a *App, by []problem.Named) *problem.Problem {
	p := n.Unmet(a, n.Off)
	if _, resolves := n.Dependency.(Resolvable); n.Off && !resolves {
		p = &problem.Problem{What: "needs " + n.Name() + " turned off, which isn't supported"}
	}
	if p == nil {
		return nil
	}
	p.About, p.By = n.Dependency, by
	return p
}

func unmetIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		if p := n.unmet(a, n.open); p != nil && len(n.open) > 0 {
			out = append(out, *p)
		}
	}
	return out
}

func untrustedIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		t, ok := n.Dependency.(trustable)
		if !ok || slices.ContainsFunc(out, func(o problem.Problem) bool { return o.About == n.Dependency }) {
			continue
		}
		if why, err := t.untrusted(a); err == nil && why != "" {
			if p := n.unmet(a, n.by); p != nil {
				out = append(out, *p)
			}
		}
	}
	return out
}

func conflictIn(ns []node) *problem.Problem {
	for _, n := range ns {
		i := slices.IndexFunc(ns, func(o node) bool { return o.row == row{n.Dependency, true} })
		if !n.Off && i >= 0 {
			return &problem.Problem{What: problem.Spoken(n.by, "needs "+n.Name()) + " and " + problem.Spoken(ns[i].by, "holds it closed") +
				": an app can't be both running and closed for one run"}
		}
	}
	return nil
}

type unmetError struct{ problem.Problem }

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
			if p := n.unmet(a, n.by); p != nil {
				return nil, nil, unmetError{*p}
			}
			if r, ok := n.Dependency.(Resolvable); ok {
				return r.Resolve(ctx, a, n.Off, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps, nil
}
