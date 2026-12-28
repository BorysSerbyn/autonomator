package engine

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

func whatIsNeeded(lines evaluating.Input[*pointers[line]]) evaluating.Function[whatItNeeds] {
	return evaluating.Of2(lines, alongLines(lines, func(d Dependency) evaluating.Input[descriptions] { return d.(thing).tendedBy().descriptions }),
		func(lines *pointers[line], below []descriptions) whatItNeeds {
			all := descriptions{}
			for _, ds := range below {
				maps.Copy(all, ds)
			}
			return whatItNeeds{lines.each(), all}
		})
}

func (g *graph) needs(n thing) evaluating.Function[whatItNeeds] {
	t := n.tendedBy()
	t.needed = whatIsNeeded(&t.lines)
	return t.needed
}

func (g *graph) describes(d Dependency, says evaluating.Input[DependencyFacts]) {
	t := d.(thing).tendedBy()
	t.descriptions = g.evaluator(d.(thing), "what it says of itself", evaluating.Of2(says, g.needs(d.(thing)), func(is DependencyFacts, needs whatItNeeds) descriptions {
		is.Name, is.Called = cmp.Or(is.Name, d.Name()), cmp.Or(is.Called, d.called())
		needs.are[d] = described{is, needs.lines}
		return needs.are
	}))
}

func whatItSays(d Dependency) DependencyFacts {
	return evaluating.Now(d.(thing).tendedBy().descriptions)[d].is
}

func (w whatItNeeds) all() []need {
	return needsAlong(edgesIn(w.lines), func(d Dependency) []edge { return edgesIn(w.are[d].lines) })
}

func (w whatItNeeds) rows(untrusted ...problem.Problem) []DependencyFacts {
	ns := w.all()
	out := make([]DependencyFacts, len(ns))
	for i, n := range ns {
		by := make([]said.Text, len(n.users))
		for j, d := range n.users {
			by[j] = who(d)
		}
		out[i] = w.are[n.to].is
		out[i].Off, out[i].By = n.off, by
		out[i].TrustedToo = slices.ContainsFunc(untrusted, func(p problem.Problem) bool {
			return slices.ContainsFunc(trustedWith(ns[i:i+1]), func(o needsTrust) bool { return p.On == problem.Thing(o) })
		})
	}
	return out
}

type knowsMore interface {
	Dependency
	asOfNow(*DependencyFacts)
}

func (g *graph) asOfNow(rows []DependencyFacts) {
	for _, d := range all[knowsMore](g) {
		for i, r := range rows {
			if r.Name == d.Name() && r.Called == d.called() {
				d.asOfNow(&rows[i])
			}
		}
	}
}

type dependent struct {
	by  pausable
	off bool
}

type dependents map[Dependency][]dependent

func (g *graph) dependents() dependents {
	out := dependents{}
	for _, x := range installed[pausable](g) {
		for _, n := range needsBelow(x) {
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
