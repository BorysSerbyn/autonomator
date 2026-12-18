package statustree

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
)

type Node interface {
	problem.Thing
	Key() string
	Problems() []problem.Problem
	Below() []Node
}

type Passer interface {
	Passing(own []problem.Problem) (passed []problem.Problem, below bool)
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

func passed(n Node) ([]problem.Problem, bool) {
	own := n.Problems()
	if p, ok := n.(Passer); ok {
		return p.Passing(own)
	}
	return own, true
}

func ProblemsBelow(heads ...Node) []problem.Problem {
	var out []problem.Problem
	walk(heads, func(n Node) bool {
		ps, below := passed(n)
		if slices.Contains(heads, n) {
			ps, below = n.Problems(), true
		}
		for _, p := range ps {
			p.On = n
			out = append(out, p)
		}
		return below && problem.Blocking(ps) == nil
	})
	return out
}

func PassedUp(n Node) []problem.Problem {
	ps, below := passed(n)
	if below {
		return ProblemsBelow(n)
	}
	for i := range ps {
		ps[i].On = n
	}
	return ps
}

func Unmet(ns []Node) []problem.Problem {
	var out []problem.Problem
	for _, n := range blocked(ns) {
		p := problem.Blocking(n.Problems())
		p.On = n
		out = append(out, *p)
	}
	return out
}

func blocked(ns []Node) []Node {
	var out []Node
	walk(ns, func(n Node) bool {
		if problem.Blocking(n.Problems()) != nil {
			out = append(out, n)
			return false
		}
		return true
	})
	return out
}
