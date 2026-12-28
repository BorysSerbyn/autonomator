package engine

import (
	"maps"
	"reflect"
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
	along() any
	itsHooks() []Hook
}

type appHook interface {
	Hook
	goes(of thing) evaluating.Input[hookGoes]
}

type hookGoes struct {
	as    *runstatus.Element
	wrong *problem.Problem
}

type tending struct {
	g         *graph
	hooks     []appHook
	sensors   []Hook
	checker   Hook
	taker     Hook
	streams   []*heldStream
	starters  []Hook
	reporters []Hook
	stuck     namedValue[[]string]
	lines     value[pointers[line]]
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

func isAmong(hook string, these *[]string) bool { return these != nil && slices.Contains(*these, hook) }

func (t *tending) seesWhatsStuck() {
	var stuck []string
	for _, h := range t.hooks {
		if t.g.disp.IsStuck(h.Name()) {
			stuck = append(stuck, h.Name())
		}
	}
	if stuck == nil {
		t.stuck.Store(nil)
		return
	}
	t.stuck.Store(&stuck)
}

func (t *tending) along() any { return t.lines.Load() }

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

type described struct {
	is    DependencyFacts
	lines []line
}

func (d described) Same(as described) bool {
	return slices.Equal(d.lines, as.lines) && reflect.DeepEqual(d.is, as.is)
}

type descriptions map[statustree.Node]described

func (ds descriptions) Same(as descriptions) bool { return maps.EqualFunc(ds, as, described.Same) }

type whatItNeeds struct {
	lines []line
	are   descriptions
}

type judged struct {
	needed       evaluating.Function[whatItNeeds]
	descriptions *evaluating.Output[descriptions]
	verdict      *evaluating.Output[statustree.Verdict]
	status       *evaluating.Output[*statustree.Status]
}
