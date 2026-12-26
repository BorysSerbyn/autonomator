package statustree

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Node interface {
	Key() string
	Name() string
	Below() []Node
	Verdict() Verdict
}

type Verdict struct {
	Problems []problem.Problem
	nothing  bool
}

var JudgesNothing = Verdict{nothing: true}

type RunNode interface {
	Node
	Activity() Activity
}

type Activity struct {
	Off    bool
	Idling bool
}

type answer struct {
	Verdict
	Activity
}

type Reading interface {
	Node
	Ready() bool
}

func Ready(n Node) bool {
	r, reads := n.(Reading)
	return !reads || r.Ready()
}

type Rereading interface{ StillToCheck() bool }

func toCheck(n Node) bool {
	r, reads := n.(Rereading)
	return !Ready(n) || reads && r.StillToCheck()
}

func VerdictOf(n Node) Verdict {
	if !Ready(n) {
		return Verdict{}
	}
	return n.Verdict()
}

func ask(n Node) answer {
	a := answer{Verdict: VerdictOf(n), Activity: Activity{Idling: true}}
	a.Problems = withTending(n, a.Problems)
	if r, runs := n.(RunNode); runs {
		a.Activity = r.Activity()
	}
	return a
}

func ProblemsOf(n Node) []problem.Problem { return withTending(n, VerdictOf(n).Problems) }

func withTending(n Node, own []problem.Problem) []problem.Problem {
	if t, ok := n.(Tended); ok {
		own = slices.Concat(own, t.TendingProblems())
	}
	return own
}

type Tended interface {
	Elements() []runstatus.Element
	TendingProblems() []problem.Problem
}

type UserDefined interface {
	Node
	DefinedByAFile()
}

type Offerer interface{ Offers() any }

type JudgedElsewhere interface{ Judgement() *Judgement }

type Judgement struct {
	Status runstatus.NodeStatus
	Passes []problem.Problem
}

func judgementOf(n Node) *Judgement {
	if e, ok := n.(JudgedElsewhere); ok {
		return e.Judgement()
	}
	return nil
}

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

func (v answer) passed() (problems []problem.Problem, below bool) {
	if !v.Off {
		return v.Problems, true
	}
	return slices.DeleteFunc(slices.Clone(v.Problems), func(p problem.Problem) bool { return !p.PassesPause }), false
}

func (t *Tree) unmet(ns []Node) []problem.Problem {
	var out []problem.Problem
	t.walk(ns, func(n Node) bool {
		p := problem.Blocking(t.verdict(n).Problems)
		if p != nil {
			p.On = n
			out = append(out, *p)
		}
		return p == nil
	})
	return out
}

func Reaching(heads ...Node) []problem.Problem {
	return NewTree(time.Time{}).Reaching(heads...)
}

func Unmet(ns []Node) []problem.Problem { return NewTree(time.Time{}).Unmet(ns) }
