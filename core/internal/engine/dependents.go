package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

func needsOfIts(n thing) evaluating.Input[[]dependsOn] {
	return evaluating.Each(n.tendedBy().ItsLines(), func(along looper.Lines) (each []evaluating.Input[dependsOn]) {
		for _, l := range along {
			if d, is := l.To.(Dependency); is {
				each = append(each, evaluating.Of1(d.(thing).tendedBy().description, func(is *described) dependsOn { return dependsOn{is, l.Off} }))
			}
		}
		return each
	})
}

func (g *graph) describes(d Dependency, says evaluating.Input[DependencyFacts]) {
	n := d.(thing)
	n.tendedBy().description = looper.Evaluator(n, WhatItSays, evaluating.Of2(says, needsOfIts(n), func(is DependencyFacts, needs []dependsOn) *described {
		is.Name, is.Called = cmp.Or(is.Name, d.Name()), cmp.Or(is.Called, d.called())
		return &described{d, is, needs}
	}))
}

func whatItSays(d Dependency) DependencyFacts {
	return evaluating.Now(d.(thing).tendedBy().description).is
}

type neededBy struct {
	dependsOn
	users []Named
}

func allNeeded(heads []dependsOn) []neededBy {
	says := map[edge]dependsOn{}
	edges := func(needs []dependsOn) (es []edge) {
		for _, n := range needs {
			e := edge{n.of.(Dependency), n.off}
			says[e] = n
			es = append(es, e)
		}
		return es
	}
	var all []neededBy
	for _, n := range needsAlong(edges(heads), func(e edge) []edge { return edges(says[e].needs) }) {
		all = append(all, neededBy{says[n.edge], n.users})
	}
	return all
}

func dependencyRows(needs []dependsOn, untrusted ...problem.Problem) []DependencyFacts {
	rows := []DependencyFacts{}
	for _, n := range allNeeded(needs) {
		row := n.is
		row.Off = n.off
		for _, d := range n.users {
			row.By = append(row.By, who(d))
		}
		row.TrustedToo = slices.ContainsFunc(untrusted, func(p problem.Problem) bool { return p.On == problem.Thing(n.of) }) ||
			row.Automation != nil && !row.Automation.Trusted
		rows = append(rows, row)
	}
	return rows
}

type dependent struct {
	by  pausable
	off bool
}

type dependents map[Dependency][]dependent

func (g *graph) dependents() dependents {
	out := dependents{}
	for x := range installed[pausable](g) {
		for _, n := range itsOwnNeeds(x) {
			if row := (dependent{x, n.off}); !slices.Contains(out[n.to], row) {
				out[n.to] = append(out[n.to], row)
			}
		}
	}
	for _, rows := range out {
		slices.SortStableFunc(rows, func(x, y dependent) int { return strings.Compare(x.by.Name(), y.by.Name()) })
	}
	return out
}

func (d dependents) on(thing Dependency) (out []DependentFacts) {
	for _, r := range d[thing] {
		out = append(out, DependentFacts{r.by.Name(), r.off})
	}
	return out
}

type standsOnMore interface{ standsOn() []string }

func (g *graph) usersOf(o definedByFile, besides []definedByFile) (by []string) {
	for x := range installed[definedByFile](g) {
		used := slices.ContainsFunc(edgesOf(x), func(e edge) bool { return e.to.Key() == o.Key() })
		if more, does := x.(standsOnMore); does {
			used = used || slices.Contains(more.standsOn(), o.Key())
		}
		if used && !slices.Contains(besides, x) {
			by = append(by, calledByKey(x.Key()))
		}
	}
	slices.Sort(by)
	return by
}

func usedBy(o definedByFile, by []string) error {
	return fmt.Errorf("%s is used by the %s: change them first", o.Name(), strings.Join(by, ", the "))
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
