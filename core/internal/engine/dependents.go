package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func (a *App) dependencyRows(ns []need, untrusted ...problem.Problem) []DependencyFacts {
	out := make([]DependencyFacts, len(ns))
	for i, n := range ns {
		by := make([]said.Text, len(n.users))
		for j, d := range n.users {
			by[j] = who(d)
		}
		d := n.to
		out[i] = DependencyFacts{Name: d.Name(), Called: d.called(), Off: n.off, By: by,
			TrustedToo: slices.ContainsFunc(untrusted, func(p problem.Problem) bool {
				return slices.ContainsFunc(trustedWith(ns[i:i+1]), func(o UserDefined) bool { return p.On == problem.Thing(o) })
			})}
		d.describe(a, &out[i])
	}
	return out
}

type dependents map[Dependency][]DependentFacts

func (g *graph) dependents() dependents {
	out := dependents{}
	for _, x := range installed[pausable](g) {
		for _, n := range needsBelow(x) {
			if row := (DependentFacts{x.Name(), n.off}); !slices.Contains(out[n.to], row) {
				out[n.to] = append(out[n.to], row)
			}
		}
	}
	for _, rows := range out {
		slices.SortStableFunc(rows, func(x, y DependentFacts) int { return strings.Compare(x.Name, y.Name) })
	}
	return out
}

func (d dependents) on(thing Dependency) []DependentFacts { return d[thing] }

func notInUse(g *graph, s Store, name string) error {
	by := []DependentFacts{}
	if n, ok := g.at(s, name).(Dependency); ok {
		by = g.dependents().on(n)
	}
	return s.inUse(name, by)
}

type dependentsAsked struct{ Name string }

func (q *dependentsAsked) answer(_ context.Context, g *graph) (any, error) {
	if d, ok := g.installedOwner(q.Name).(Dependency); ok {
		return g.dependents().on(d), nil
	}
	return []DependentFacts{}, nil
}

func namesOf(rows []DependentFacts, off bool) []string {
	var out []string
	for _, r := range rows {
		if r.Off == off {
			out = append(out, r.Name)
		}
	}
	return out
}
