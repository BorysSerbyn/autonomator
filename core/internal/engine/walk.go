package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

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

type passesUp interface {
	passing(own []problem.Problem) (passed []problem.Problem, below bool)
}

func passed(n Node) ([]problem.Problem, bool) {
	own := n.Problems()
	if p, ok := n.(passesUp); ok {
		return p.passing(own)
	}
	return own, true
}

func problemsBelow(heads ...Node) []problem.Problem {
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

func passedUp(n Node) []problem.Problem {
	ps, below := passed(n)
	if below {
		return problemsBelow(n)
	}
	for i := range ps {
		ps[i].On = n
	}
	return ps
}

func blockedBelow(ns []Node) []Node {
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

func reasonOf(p problem.Problem) runstatus.Reason {
	return runstatus.Reason{Target: p.Target(), Text: p.What.String(), Fix: p.Fix.String(), Health: runstatus.Health(p.Severity), Setup: p.Setup}
}

func reasonsOf(ps []problem.Problem) []runstatus.Reason {
	out := []runstatus.Reason{}
	for _, p := range ps {
		out = append(out, reasonOf(p))
	}
	return out
}

func reasonsBelow(n Node) []runstatus.Reason { return reasonsOf(problemsBelow(n)) }

func reasonsWithUntrusted(found, untrusted []problem.Problem) []runstatus.Reason {
	for _, u := range untrusted {
		if !slices.ContainsFunc(found, func(p problem.Problem) bool { return p.On == u.On }) {
			found = append(found, u)
		}
	}
	return reasonsOf(found)
}
