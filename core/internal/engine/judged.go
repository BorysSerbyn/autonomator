package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	hooks := evaluating.Each(evaluating.Fixed(t), func(t *tending) (each []evaluating.Input[hookGoes]) {
		for _, h := range t.hooks {
			each = append(each, h.goes(of))
		}
		return each
	})
	streams := evaluating.Each(evaluating.Fixed(t), func(t *tending) (each []evaluating.Input[*problem.Problem]) {
		for _, s := range t.streams {
			each = append(each, evaluating.Of1(s.failing(of, s.Name), s.cant))
		}
		return each
	})
	return g.evaluator(of, HowItsHooksGo, evaluating.Of2(hooks, streams, howHooksGo))
}

func (n *stateAndLog) failing(of thing, stream string) evaluating.Input[*streams.Failure] {
	says := evaluating.State(partOf(of.Key(), logOf(stream)), func() *streams.Failure { return n.log().Failing() })
	return evaluating.Of3(&n.opened, &n.ended, says, func(_ *streams.Log, ended *bool, failing *streams.Failure) *streams.Failure {
		if ended != nil {
			return nil
		}
		return failing
	})
}

func howHooksGo(hooks []hookGoes, streams []*problem.Problem) hooksGo {
	is := hooksGo{elements: []runstatus.Element{}}
	for _, h := range hooks {
		if h.as != nil && h.as.Kind != "" {
			is.elements = append(is.elements, *h.as)
		}
		if h.wrong != nil {
			is.problems = append(is.problems, *h.wrong)
		}
	}
	for _, p := range streams {
		if p != nil {
			is.problems = append(is.problems, *p)
		}
	}
	return is
}

func (g *graph) judges(of thing, verdict evaluating.Function[statustree.Verdict], but ...func(line) bool) {
	t := of.tendedBy()
	t.verdict = g.evaluator(of, TheVerdict, verdict)
	t.status = g.evaluator(of, TheStatus, evaluating.Of2(t.verdict, statusesAlong(&t.lines, but...), func(is statustree.Verdict, below []*statustree.Status) *statustree.Status {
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

func howMany[N statustree.Node](lines *pointers[line]) (many int) {
	for _, l := range lines.each() {
		if _, is := l.to.(N); is {
			many++
		}
	}
	return many
}
