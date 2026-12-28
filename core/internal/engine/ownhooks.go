package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type thing interface {
	statustree.Node
	joined(g *graph)
	tend(g *graph)
	tendedBy() *tending
	check() Hook
	itsHooks() []Hook
}

type appHook interface {
	Hook
	failure() *problem.Problem
	inForceAs() evaluating.Input[*runstatus.Element]
}

type tending struct {
	g        *graph
	hooks    []appHook
	sensors  []Hook
	checker  Hook
	taker    Hook
	streams  []*heldStream
	starters []Hook
	hanging  namedValue[[]string]
	lines    value[pointers[line]]
	evaluators
	judged
}

type line struct {
	to  statustree.Node
	off bool
}

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (t *tending) goTo(is []line) (moved bool) {
	if moved = !slices.Equal(t.goesTo(), is); moved {
		t.lines.Store(new(pointers[line](is)))
	}
	return moved
}

func (t *tending) goesTo() []line { return t.lines.Load().each() }

func (t *tending) hasLine(l line) bool { return slices.Contains(t.goesTo(), l) }

func lineTo[T statustree.Node](from thing) (to T) {
	for _, l := range from.tendedBy().goesTo() {
		if is, ok := l.to.(T); ok {
			return is
		}
	}
	return to
}

func nodesBelow(n statustree.Node) (below []statustree.Node) {
	for _, l := range n.(thing).tendedBy().goesTo() {
		below = append(below, l.to)
	}
	return below
}

func (t *tending) hangs(hook string) bool {
	is := t.hanging.Load()
	return is != nil && slices.Contains(*is, hook)
}

func (t *tending) check() Hook { return t.checker }

func (t *tending) itsHooks() []Hook {
	var all []Hook
	for _, h := range t.hooks {
		all = append(all, h)
	}
	return all
}

func restartTheDaemon() said.Text {
	return said.T("restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}

type evaluates struct {
	hook *Evaluator
	puts evaluating.Heard
}

type evaluators struct {
	each []evaluates
}

func (es *evaluators) evaluates(is evaluates) { es.each = append(es.each, is) }

func (es *evaluators) evaluatorsOn() (on []trigger) {
	for _, e := range es.each {
		on = append(on, e.hook.on()...)
	}
	return on
}

type judged struct {
	verdict *evaluating.Output[statustree.Verdict]
	status  *evaluating.Output[*statustree.Status]
}
