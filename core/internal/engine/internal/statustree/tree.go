package statustree

import (
	"slices"
	"time"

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

type reading func(n Node) []problem.Problem

func (read reading) passed(n Node) ([]problem.Problem, bool) {
	own := read(n)
	if p, ok := n.(Passer); ok {
		return p.Passing(slices.Clone(own))
	}
	return own, true
}

func (read reading) below(heads ...Node) []problem.Problem {
	var out []problem.Problem
	walk(heads, func(n Node) bool {
		ps, below := read(n), true
		if !slices.Contains(heads, n) {
			ps, below = read.passed(n)
		}
		for _, p := range ps {
			p.On = n
			out = append(out, p)
		}
		return below && problem.Blocking(ps) == nil
	})
	return out
}

func (read reading) passedUp(n Node) []problem.Problem {
	ps, below := read.passed(n)
	if below {
		return read.below(n)
	}
	for i := range ps {
		ps[i].On = n
	}
	return ps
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

func ProblemsBelow(heads ...Node) []problem.Problem {
	return NewTree(time.Time{}).ProblemsBelow(heads...)
}

func PassedUp(n Node) []problem.Problem { return NewTree(time.Time{}).PassedUp(n) }

func Unmet(ns []Node) []problem.Problem { return NewTree(time.Time{}).Unmet(ns) }
