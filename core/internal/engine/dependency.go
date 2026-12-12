package engine

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Dependency interface {
	Name() string
	Unmet(a *App) *problem.Problem
	NeedsConsent() bool
	appUse() (name string, held bool)
}

func consentsOf(deps []Dependency) []string {
	var out []string
	for _, d := range deps {
		if d.NeedsConsent() {
			out = append(out, d.Name())
		}
	}
	return out
}

type Dependent interface {
	Name() string
	Dependencies(a *App) []Dependency
}

const pluginKind = "plugin"

type DependentView struct {
	Kind string `json:"kind" jsonschema:"enum=plugin,enum=program,enum=hook,enum=stream"`
	Name string `json:"name"`
}

func (v *DependentView) UnmarshalJSON(b []byte) error {
	type plain DependentView
	return former.Unmarshal(b, (*plain)(v))
}

type reached struct {
	Dependency
	via DependentView
}

func through(via DependentView, deps []Dependency) []Dependency {
	out := make([]Dependency, len(deps))
	for i, d := range deps {
		out[i] = reached{d, via}
	}
	return out
}

func unwrap(d Dependency) (Dependency, DependentView) {
	if r, ok := d.(reached); ok {
		return r.Dependency, r.via
	}
	return d, DependentView{}
}

func unmetOf(a *App, x Dependent) []problem.Problem { return unmet(a, x.Dependencies(a)) }

func unmet(a *App, deps []Dependency) []problem.Problem {
	var out []problem.Problem
	for _, g := range grouped(deps) {
		if p := g.unmet(a); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

type group struct {
	Dependency
	by []DependentView
}

func grouped(deps []Dependency) []group {
	var out []group
	at := map[string]int{}
	for _, d := range deps {
		inner, via := unwrap(d)
		i, seen := at[inner.Name()]
		if !seen {
			i, at[inner.Name()] = len(out), len(out)
			out = append(out, group{Dependency: inner})
		}
		if !slices.Contains(out[i].by, via) {
			out[i].by = append(out[i].by, via)
		}
	}
	return out
}

func (g group) unmet(a *App) *problem.Problem {
	found := g.Unmet(a)
	if found == nil {
		return nil
	}
	p := *found
	p.Text = spokenBy(g.by, p.Text)
	if len(g.by) == 1 && g.by[0].Kind == programs.KindStream {
		p.Stream = g.by[0].Name
	}
	return &p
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

func blocks(ps []problem.Problem) bool {
	return slices.ContainsFunc(ps, func(p problem.Problem) bool { return p.Outcome == "" })
}

type unmetError struct{ problem.Problem }

func (e unmetError) Error() string { return e.Err().Error() }

type Resolvable interface {
	Dependency
	Resolve(ctx context.Context, a *App, c claim) (release func(), keep *os.File, err error)
}

type claim struct {
	by    string
	holds bool
}

var turnPoll = 500 * time.Millisecond

type turnStep func() (release func(), inherit *os.File, err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func meet(ctx context.Context, a *App, c claim, deps []Dependency) []turnStep {
	groups := grouped(deps)
	slices.SortFunc(groups, func(x, y group) int { return strings.Compare(x.Name(), y.Name()) })
	steps := make([]turnStep, len(groups))
	for i, g := range groups {
		steps[i] = func() (func(), *os.File, error) {
			if p := g.unmet(a); p != nil {
				return nil, nil, unmetError{*p}
			}
			if r, ok := g.Dependency.(Resolvable); ok {
				return r.Resolve(ctx, a, c)
			}
			return func() {}, nil, nil
		}
	}
	return steps
}
