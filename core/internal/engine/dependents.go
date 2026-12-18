package engine

import (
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
		d := n.Dependency()
		out[i] = DependencyFacts{Name: d.Name(), Called: d.called(), Off: n.off, By: by,
			TrustedToo: slices.ContainsFunc(untrusted, func(p problem.Problem) bool { return p.On == d })}
		d.describe(a, &out[i])
	}
	return out
}

type dependents map[Dependency][]DependentFacts

func (g *graph) dependents() dependents {
	out := dependents{}
	for _, x := range installed[owner](g) {
		for _, n := range needsBelow(x) {
			if row := (DependentFacts{x.Name(), n.off}); !slices.Contains(out[n.Dependency()], row) {
				out[n.Dependency()] = append(out[n.Dependency()], row)
			}
		}
	}
	for _, rows := range out {
		slices.SortStableFunc(rows, func(x, y DependentFacts) int { return strings.Compare(x.Name, y.Name) })
	}
	return out
}

func (d dependents) on(thing Dependency) []DependentFacts { return d[thing] }

func namesOf(rows []DependentFacts, off bool) []string {
	var out []string
	for _, r := range rows {
		if r.Off == off {
			out = append(out, r.Name)
		}
	}
	return out
}
