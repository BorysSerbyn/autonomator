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
	Name() string
	Unmet(a *App, off bool) *problem.Problem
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
	by, open, users []problem.Named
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

func blocking(p problem.Problem) bool { return p.Outcome == "" }

func outcomeOf(p problem.Problem) runstatus.Outcome {
	return cmp.Or(p.Outcome, runstatus.OutcomeFailed)
}

func (n node) unmet(a *App, by []problem.Named) *problem.Problem {
	p := n.Unmet(a, n.Off)
	if p == nil {
		return nil
	}
	p.About, p.By, p.Outcome = n.Dependency, by, n.outcome()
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
		if slices.ContainsFunc(out, func(o problem.Problem) bool { return o.About == n.Dependency }) {
			continue
		}
		if !n.untrusted(a).IsZero() {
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
			return &problem.Problem{What: said.F("%s and %s: an app can't be both running and closed for one run", problem.Spoken(n.by, said.T("needs "+n.Name())), problem.Spoken(ns[i].by, said.T("holds it closed")))}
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
