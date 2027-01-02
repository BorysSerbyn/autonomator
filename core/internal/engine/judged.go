package engine

import (
	"cmp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	streams := evaluating.Each(evaluating.Fixed(t), func(t *tending) (each []evaluating.Input[*problem.Problem]) {
		for _, s := range t.streams {
			each = append(each, evaluating.Of1(s.failing(), s.cant))
		}
		return each
	})
	return looper.Evaluator(of, HowItsHooksGo, evaluating.Of2(looper.HowItsHooksGo(of), streams, t.howHooksGo))
}

var shownAs = map[looper.Kind]runstatus.ElementKind{looper.ASensor: runstatus.Sensor, looper.AController: runstatus.Controller, looper.AnActuator: runstatus.Actuator}

func (t *tending) howHooksGo(hooks []looper.Goes, streams []*problem.Problem) hooksGo {
	is := hooksGo{elements: []runstatus.Element{}}
	for _, h := range hooks {
		if kind, shows := shownAs[h.Kind()]; shows && h.InForce {
			is.elements = append(is.elements, runstatus.Element{Kind: kind, Name: h.Name(), Short: h.Short(), WokenBy: wokenBy(h.WokenBy)})
		}
		if p := t.whatsWrong(h); p != nil {
			is.problems = append(is.problems, *p)
		}
	}
	for _, p := range streams {
		if p != nil {
			is.problems = append(is.problems, *p)
		}
	}
	return is
}

func wokenBy(each []looper.Waker) (by runstatus.Waker) {
	for _, w := range each {
		switch w.Stream {
		case "":
			by.Thing = cmp.Or(w.Thing, by.Thing)
		case theClock:
			by.Schedule = w.Which
		case string(looper.ItsTime), string(eachSecond):
			by.Schedule = "@every " + w.Which
		default:
			by.Stream = w.Stream
		}
	}
	return by
}

func (g *graph) judges(of thing, verdict evaluating.Function[statustree.Verdict], but ...func(looper.Line) bool) {
	t := of.tendedBy()
	t.verdict = looper.Evaluator(of, TheVerdict, verdict)
	t.status = looper.Evaluator(of, TheStatus, evaluating.Of2(t.verdict, statusesAlong(t.ItsLines(), but...), func(is statustree.Verdict, below []*statustree.Status) *statustree.Status {
		return statustree.StatusOf(of, is, below)
	}))
}

func judgesNothing(hooks hooksGo) statustree.Verdict {
	return hooks.shownIn(statustree.Verdict{OnNothing: true})
}

func statusesAlong(lines evaluating.Input[looper.Lines], but ...func(looper.Line) bool) evaluating.Input[[]*statustree.Status] {
	return evaluating.Each(lines, func(along looper.Lines) (each []evaluating.Input[*statustree.Status]) {
		seen := map[looper.Thing]bool{}
		for _, l := range along {
			if seen[l.To] || len(but) > 0 && !but[0](l) {
				continue
			}
			seen[l.To] = true
			each = append(each, l.To.(thing).tendedBy().status)
		}
		return each
	})
}

func alongLines[N statustree.Node, V any](lines evaluating.Input[looper.Lines], of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(lines, func(along looper.Lines) (each []evaluating.Input[V]) {
		for _, l := range along {
			if x, is := l.To.(N); is {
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

func howMany[N statustree.Node](lines looper.Lines) (many int) {
	for _, l := range lines {
		if _, is := l.To.(N); is {
			many++
		}
	}
	return many
}
