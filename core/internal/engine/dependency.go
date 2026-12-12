package engine

import (
	"context"
	"maps"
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
	var order []string
	found, by := map[string]*problem.Problem{}, map[string][]DependentView{}
	for _, d := range deps {
		inner, via := unwrap(d)
		name := inner.Name()
		p, seen := found[name]
		if !seen {
			p = inner.Unmet(a)
			found[name] = p
			if p != nil {
				order = append(order, name)
			}
		}
		if p != nil && !slices.Contains(by[name], via) {
			by[name] = append(by[name], via)
		}
	}
	out := make([]problem.Problem, 0, len(order))
	for _, name := range order {
		p, who := *found[name], by[name]
		p.Text = spokenBy(who, p.Text)
		if len(who) == 1 && who[0].Kind == programs.KindStream {
			p.Stream = who[0].Name
		}
		out = append(out, p)
	}
	return out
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
	by           string
	turn, dryRun bool
}

var turnPoll = 500 * time.Millisecond

type turnStep func() (release func(), inherit *os.File, err error)

type waitError struct{ reason string }

func (e waitError) Error() string { return e.reason }

func meeting(ctx context.Context, a *App, c claim, deps []Dependency) []turnStep {
	byName := map[string][]Dependency{}
	for _, d := range deps {
		inner, _ := unwrap(d)
		byName[inner.Name()] = append(byName[inner.Name()], d)
	}
	var steps []turnStep
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		group := byName[name]
		inner, _ := unwrap(group[0])
		steps = append(steps, func() (func(), *os.File, error) {
			if ps := unmet(a, group); len(ps) > 0 {
				return nil, nil, unmetError{ps[0]}
			}
			if r, ok := inner.(Resolvable); ok {
				return r.Resolve(ctx, a, c)
			}
			return func() {}, nil, nil
		})
	}
	return steps
}
