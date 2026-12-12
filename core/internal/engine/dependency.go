package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Dependency interface {
	Name() string
	Unmet(a *App) *problem.Problem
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

func meet(a *App, deps []Dependency) error {
	if ps := unmet(a, deps); len(ps) > 0 {
		return unmetError{ps[0]}
	}
	return nil
}
