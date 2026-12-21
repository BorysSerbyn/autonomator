package statustree

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

type Node interface {
	Key() string
	Name() string
	Problems() []problem.Problem
	Below() []Node
}

type Passer interface {
	Passes(own problem.Problem) bool
	PassesBelow() bool
}

type Holder interface{ Held() bool }

type Notifier interface{ Notifies() bool }

type UserDefined interface {
	Node
	DefinedByAFile()
}

type Offerer interface{ Offers() any }

type Combiner interface {
	Combined(offered []any) []problem.Problem
}

func (t *Tree) walk(heads []Node, visit func(n Node) (below bool)) {
	seen := map[Node]bool{}
	var down func(ns []Node)
	down = func(ns []Node) {
		for _, n := range ns {
			if !seen[n] {
				seen[n] = true
				if visit(n) {
					down(t.below(n))
				}
			}
		}
	}
	down(heads)
}

func passed(n Node, own []problem.Problem) ([]problem.Problem, bool) {
	p, ok := n.(Passer)
	if !ok {
		return own, true
	}
	return slices.DeleteFunc(slices.Clone(own), func(o problem.Problem) bool { return !p.Passes(o) }), p.PassesBelow()
}

func (t *Tree) from(start []Node, headsShowAll bool) []problem.Problem {
	var out []problem.Problem
	t.walk(start, func(n Node) bool {
		ps, below := t.problems(n), true
		if !headsShowAll || !slices.Contains(start, n) {
			ps, below = passed(n, ps)
		}
		for _, p := range ps {
			p.On = n
			out = append(out, p)
		}
		return below && problem.Blocking(ps) == nil
	})
	return out
}

func (t *Tree) unmet(ns []Node) []problem.Problem {
	var out []problem.Problem
	t.walk(ns, func(n Node) bool {
		p := problem.Blocking(t.problems(n))
		if p != nil {
			p.On = n
			out = append(out, *p)
		}
		return p == nil
	})
	return out
}

func ProblemsBelow(heads ...Node) []problem.Problem {
	return NewTree(time.Time{}).ProblemsBelow(heads...)
}

func PassedUp(n Node) []problem.Problem { return NewTree(time.Time{}).PassedUp(n) }

func Unmet(ns []Node) []problem.Problem { return NewTree(time.Time{}).Unmet(ns) }
