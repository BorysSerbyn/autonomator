package statustree

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Node interface {
	problem.Thing
	Kind() runstatus.Kind
	Problems() []problem.Problem
	Below() []Node
}

func Key(n Node) string {
	if n.Name() == "" || n.Kind() == runstatus.Kindless {
		return string(n.Kind()) + n.Name()
	}
	return string(n.Kind()) + ":" + n.Name()
}

type Passer interface {
	Passes(own problem.Problem) bool
	PassesBelow() bool
}

type Holder interface{ Held() bool }

type Notifier interface{ Notifies() bool }

func walk(heads []Node, visit func(n Node) (below bool)) {
	seen := map[Node]bool{}
	var down func(ns []Node)
	down = func(ns []Node) {
		for _, n := range ns {
			if !seen[n] {
				seen[n] = true
				if visit(n) {
					down(n.Below())
				}
			}
		}
	}
	down(heads)
}

type reading func(n Node) []problem.Problem

func passed(n Node, own []problem.Problem) ([]problem.Problem, bool) {
	p, ok := n.(Passer)
	if !ok {
		return own, true
	}
	return slices.DeleteFunc(slices.Clone(own), func(o problem.Problem) bool { return !p.Passes(o) }), p.PassesBelow()
}

func (read reading) from(start []Node, headsShowAll bool) []problem.Problem {
	var out []problem.Problem
	walk(start, func(n Node) bool {
		ps, below := read(n), true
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

func (read reading) unmet(ns []Node) []problem.Problem {
	var out []problem.Problem
	walk(ns, func(n Node) bool {
		p := problem.Blocking(read(n))
		if p != nil {
			p.On = n
			out = append(out, *p)
		}
		return p == nil
	})
	return out
}

func ProblemsBelow(heads ...Node) []problem.Problem { return reading(Node.Problems).from(heads, true) }

func PassedUp(n Node) []problem.Problem { return reading(Node.Problems).from([]Node{n}, false) }

func Unmet(ns []Node) []problem.Problem { return reading(Node.Problems).unmet(ns) }
