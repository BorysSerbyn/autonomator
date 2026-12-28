package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type hooksGo struct {
	elements []runstatus.Element
	problems []problem.Problem
}

func (v hooksGo) shownIn(is statustree.Verdict) statustree.Verdict {
	is.Elements, is.Problems = v.elements, append(is.Problems[:len(is.Problems):len(is.Problems)], v.problems...)
	return is
}

func (g *graph) hooksGoing(of thing) *evaluating.Output[hooksGo] {
	t := of.tendedBy()
	inForce := evaluating.Each(evaluating.Fixed(t), func(t *tending) (each []evaluating.Input[*runstatus.Element]) {
		for _, h := range t.hooks {
			each = append(each, h.inForceAs())
		}
		return each
	})
	streams := evaluating.Each(evaluating.Fixed(t), func(t *tending) (each []evaluating.Input[*problem.Problem]) {
		for _, s := range t.streams {
			each = append(each, evaluating.Of1(s.failing(of, s.Name), s.cant))
		}
		return each
	})
	ran := evaluating.State(partOf(of.Key(), howItsHooksRan), func() []*problem.Problem {
		failed := make([]*problem.Problem, len(t.hooks))
		for i, h := range t.hooks {
			failed[i] = h.failure()
		}
		return failed
	})
	return g.evaluator(of, "how its hooks go", evaluating.Of4(inForce, ran, &t.hanging, streams, howHooksGo))
}

func (n *stateAndLog) failing(of thing, stream string) evaluating.Input[*streams.Failure] {
	says := evaluating.State(partOf(of.Key(), logOf(stream)), func() *streams.Failure { return n.log().Failing() })
	return evaluating.Of2(&n.opened, says, func(_ *streams.Log, failing *streams.Failure) *streams.Failure { return failing })
}

func howHooksGo(inForce []*runstatus.Element, failed []*problem.Problem, hanging *[]string, streams []*problem.Problem) hooksGo {
	is := hooksGo{elements: []runstatus.Element{}}
	for i, e := range inForce {
		if e != nil && e.Kind != "" {
			is.elements = append(is.elements, *e)
		}
		if e != nil && failed[i] != nil {
			is.problems = append(is.problems, *failed[i])
		}
	}
	for _, p := range streams {
		if p != nil {
			is.problems = append(is.problems, *p)
		}
	}
	if hanging != nil {
		for _, began := range *hanging {
			is.problems = append(is.problems, stuckAt(began))
		}
	}
	return is
}

func stuckAt(began string) problem.Problem {
	return problem.Problem{What: said.T("it's stuck, and may be out of date: it began to " + began + " more than a minute ago and hasn't finished"), Fix: restartTheDaemon(), Severity: problem.Error, PassesPause: true}
}

func (g *graph) judges(of thing, verdict evaluating.Function[statustree.Verdict], but ...func(line) bool) {
	t := of.tendedBy()
	t.verdict = g.evaluator(of, "verdict", verdict)
	t.status = g.evaluator(of, "status", evaluating.Of2(t.verdict, statusesAlong(&t.lines, but...), func(is statustree.Verdict, below []*statustree.Status) *statustree.Status {
		return statustree.StatusOf(of, is, below)
	}))
}

func judgesNothing(hooks hooksGo) statustree.Verdict {
	return hooks.shownIn(statustree.Verdict{OnNothing: true})
}

func statusesAlong(lines evaluating.Input[*pointers[line]], but ...func(line) bool) evaluating.Input[[]*statustree.Status] {
	return evaluating.Each(lines, func(along *pointers[line]) (each []evaluating.Input[*statustree.Status]) {
		seen := map[statustree.Node]bool{}
		for _, l := range along.each() {
			of, tended := l.to.(thing)
			if !tended || seen[l.to] || len(but) > 0 && !but[0](l) {
				continue
			}
			seen[l.to] = true
			each = append(each, of.tendedBy().status)
		}
		return each
	})
}

func alongLines[N statustree.Node, V any](lines evaluating.Input[*pointers[line]], of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(lines, func(along *pointers[line]) (each []evaluating.Input[V]) {
		for _, l := range along.each() {
			if x, is := l.to.(N); is {
				each = append(each, of(x))
			}
		}
		return each
	})
}

func verdictNow(n statustree.Node) statustree.Verdict {
	return evaluating.Now(n.(thing).tendedBy().verdict)
}

func statusNow(n statustree.Node) *statustree.Status {
	return evaluating.Now(n.(thing).tendedBy().status)
}

func statusesBelow(n statustree.Node) []*statustree.Status { return statusNow(n).Below }
