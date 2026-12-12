package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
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

func cantBeOff(predicate string) *problem.Problem {
	return &problem.Problem{Text: predicate + " turned off, which isn't supported"}
}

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

func unmetIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		if p := n.Unmet(a, n.Off); p != nil && len(n.open) > 0 {
			out = append(out, spoken(*p, n.open))
		}
	}
	return out
}

func untrustedIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		p := n.Unmet(a, n.Off)
		if p != nil && p.Untrusted != "" && !slices.ContainsFunc(out, func(o problem.Problem) bool { return o.Untrusted == p.Untrusted }) {
			out = append(out, spoken(*p, n.by))
		}
	}
	return out
}

func spoken(p problem.Problem, by []problem.Named) problem.Problem {
	p.Text, p.By = spokenBy(by, p.Text), by
	return p
}

func spokenBy(by []problem.Named, predicate string) string {
	if slices.Contains(by, nil) {
		return "it " + predicate
	}
	who := make([]string, len(by))
	for i, d := range by {
		who[i] = d.Named()
	}
	if len(by) > 1 {
		predicate = strings.Replace(predicate, "needs ", "need ", 1)
	}
	return strings.Join(who, " and ") + " " + predicate
}

func conflictIn(ns []node) *problem.Problem {
	for _, n := range ns {
		i := slices.IndexFunc(ns, func(o node) bool { return o.row == row{n.Dependency, true} })
		if !n.Off && i >= 0 {
			return &problem.Problem{Text: spokenBy(n.by, "needs "+n.Name()) + " and " + spokenBy(ns[i].by, "holds it closed") +
				": an app can't be both running and closed for one run"}
		}
	}
	return nil
}

func blocks(ps []problem.Problem) bool {
	return slices.ContainsFunc(ps, func(p problem.Problem) bool { return p.Outcome == "" })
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
			if p := n.Unmet(a, n.Off); p != nil {
				return nil, nil, unmetError{spoken(*p, n.by)}
			}
			if r, ok := n.Dependency.(Resolvable); ok {
				return r.Resolve(ctx, a, n.Off, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps, nil
}
