package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func (a *App) dependencyRows(ns []node, untrusted []problem.Problem) []DependencyFacts {
	out := make([]DependencyFacts, len(ns))
	for i, n := range ns {
		by := make([]said.Text, len(n.users))
		for j, d := range n.users {
			by[j] = problem.Who(d)
		}
		out[i] = DependencyFacts{Name: n.Name(), Called: n.called(), Off: n.Off, By: by,
			TrustedToo: slices.ContainsFunc(untrusted, func(p problem.Problem) bool { return p.About == n.Dependency })}
		n.describe(a, &out[i])
	}
	return out
}

type dependents struct {
	of  map[Dependency][]DependentFacts
	err error
}

func (a *App) dependents() dependents {
	installations, err := a.installations()
	out := dependents{of: map[Dependency][]DependentFacts{}, err: err}
	for _, x := range installations {
		for _, n := range x.Dependencies(a).walk(a) {
			if row := (DependentFacts{x.Name(), n.Off}); !slices.Contains(out.of[n.Dependency], row) {
				out.of[n.Dependency] = append(out.of[n.Dependency], row)
			}
		}
	}
	for _, rows := range out.of {
		slices.SortStableFunc(rows, func(x, y DependentFacts) int { return strings.Compare(x.Name, y.Name) })
	}
	return out
}

func (d dependents) on(thing Dependency) []DependentFacts { return d.of[thing] }

func namesOf(rows []DependentFacts, off bool) []string {
	var out []string
	for _, r := range rows {
		if r.Off == off {
			out = append(out, r.Name)
		}
	}
	return out
}
