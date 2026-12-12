package engine

import (
	"context"
	"iter"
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
	Name() string
	View() DependentView
	Dependencies(a *App) Dependencies
}

type DependentView = problem.DependentView

type row = struct {
	Dependency
	Off bool
}

type Dependencies []row

func (ds *Dependencies) Add(d Dependency, off bool) { *ds = append(*ds, row{d, off}) }

func cantBeOff(what string) *problem.Problem {
	return &problem.Problem{Text: "needs " + what + " turned off, which isn't supported"}
}

type via struct {
	DependentView
	behind bool
}

type node struct {
	row
	by []via
}

func (ds Dependencies) walk(a *App) []node {
	var out []node
	at := map[row]int{}
	var visit func(ds Dependencies, by via)
	visit = func(ds Dependencies, by via) {
		for _, d := range ds {
			sub, isDependent := d.Dependency.(Dependent)
			v := by
			if isDependent {
				v.DependentView = sub.View()
			}
			i, seen := at[d]
			if !seen {
				i, at[d] = len(out), len(out)
				out = append(out, node{row: d})
			}
			if !slices.Contains(out[i].by, v) {
				out[i].by = append(out[i].by, v)
			}
			if isDependent && !seen {
				visit(sub.Dependencies(a), via{v.DependentView, v.behind || d.Unmet(a, d.Off) != nil})
			}
		}
	}
	visit(ds, via{})
	return out
}

func reachedOf[T Dependency](ns []node) iter.Seq2[T, node] {
	return func(yield func(T, node) bool) {
		for _, n := range ns {
			if d, ok := n.Dependency.(T); ok && !yield(d, n) {
				return
			}
		}
	}
}

func (n node) views(open bool) []DependentView {
	var out []DependentView
	for _, v := range n.by {
		if !open || !v.behind {
			out = append(out, v.DependentView)
		}
	}
	return out
}

func (ds Dependencies) Unmet(a *App) []problem.Problem { return unmetIn(a, ds.walk(a)) }

func unmetIn(a *App, ns []node) []problem.Problem {
	var out []problem.Problem
	for _, n := range ns {
		if by := n.views(true); len(by) > 0 {
			if p := n.Unmet(a, n.Off); p != nil {
				out = append(out, spoken(*p, by))
			}
		}
	}
	return out
}

func untrustedIn(a *App, ns []node) []string {
	var out []string
	for _, n := range ns {
		if p := n.Unmet(a, n.Off); p != nil && p.Untrusted != "" {
			out = append(out, p.Untrusted)
		}
	}
	return out
}

func spoken(p problem.Problem, by []DependentView) problem.Problem {
	p.Text, p.By = spokenBy(by, p.Text), by
	return p
}

func spokenBy(by []DependentView, predicate string) string {
	if slices.Contains(by, DependentView{}) {
		return "it " + predicate
	}
	who := make([]string, len(by))
	for i, v := range by {
		who[i] = "its " + v.Kind + " " + v.Name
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
			return &problem.Problem{Text: spokenBy(n.views(false), "needs "+n.Name()) + " and " + spokenBy(ns[i].views(false), "holds it closed") +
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
				return nil, nil, unmetError{spoken(*p, n.views(false))}
			}
			if r, ok := n.Dependency.(Resolvable); ok {
				return r.Resolve(ctx, a, n.Off, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps, nil
}
