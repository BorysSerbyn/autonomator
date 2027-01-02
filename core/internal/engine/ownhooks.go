package engine

import (
	"iter"
	"reflect"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type thing interface {
	statustree.Node
	joined(g *graph)
	tend(g *graph)
	tendedBy() *tending
	seesToItsNeeds() bool
	check() Hook
	itsHooks(yield func(Hook) bool)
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
	g           *graph
	hooks       []appHook
	sensors     []Hook
	checker     Hook
	controllers []Hook
	actuators   []Hook
	streams     []*heldStream
	stuck       state.NamedValue[stuckHooks]
	failed      whichFailed
	neededSince state.Value[time.Time]
	lines       state.Value[pointers[line]]
	circles     state.Value[[][]string]
	evaluators
	judged
}

type line struct {
	to  statustree.Node
	off bool
}

func (t *tending) joined(g *graph) { t.g = g }

func (t *tending) tendedBy() *tending { return t }

func (*tending) seesToItsNeeds() bool { return false }

func (t *tending) goTo(w state.Write, is []line) {
	if !slices.Equal(t.goesTo(), is) {
		t.lines.Store(w, new(pointers[line](is)))
	}
}

func (t *tending) itsLines() *state.Value[pointers[line]] { return &t.lines }

func (t *tending) goesTo() []line { return t.lines.Load().each() }

func (t *tending) goesInCircles(w state.Write, is [][]string) {
	if !evaluating.Same(t.itsCircles(), is) {
		t.circles.Store(w, &is)
	}
}

func (t *tending) itsCircles() [][]string {
	if is := t.circles.Load(); is != nil {
		return *is
	}
	return nil
}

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

func withAllBelow(n thing) iter.Seq[thing] {
	seen := map[thing]bool{}
	var visit func(n thing, yield func(thing) bool) bool
	visit = func(n thing, yield func(thing) bool) bool {
		if seen[n] {
			return true
		}
		if seen[n] = true; !yield(n) {
			return false
		}
		for _, l := range n.tendedBy().goesTo() {
			if below, tended := l.to.(thing); tended && !visit(below, yield) {
				return false
			}
		}
		return true
	}
	return func(yield func(thing) bool) { visit(n, yield) }
}

type stuckHooks map[string]time.Duration

func (s *stuckHooks) past(hook string) (atMost time.Duration) {
	if s == nil {
		return 0
	}
	return (*s)[hook]
}

func (t *tending) seesWhatsStuck(w state.Write) {
	stuck := stuckHooks{}
	for _, h := range t.hooks {
		if atMost := t.g.sequencer.StuckPast(h.Name()); atMost > 0 {
			stuck[h.Name()] = atMost
		}
	}
	if len(stuck) == 0 {
		t.stuck.Store(w, nil)
		return
	}
	t.stuck.Store(w, &stuck)
}

func (t *tending) check() Hook { return t.checker }

func (t *tending) itsHooks(yield func(Hook) bool) {
	for _, h := range t.hooks {
		if !yield(h) {
			return
		}
	}
}

func restartTheDaemon() said.Text {
	return said.T("restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")
}

type evaluates struct {
	hook   *Evaluator
	puts   evaluating.Heard
	health func() runstatus.Health
}

type evaluators struct {
	each []evaluates
}

func (es *evaluators) evaluates(is evaluates) { es.each = append(es.each, is) }

type described struct {
	of    statustree.Node
	is    DependencyFacts
	needs []dependsOn
}

type dependsOn struct {
	*described
	off bool
}

func (d *described) Same(as *described) bool {
	return d == as || d.of == as.of && slices.Equal(d.needs, as.needs) && reflect.DeepEqual(d.is, as.is)
}

type judged struct {
	description *evaluating.Output[*described]
	verdict     *evaluating.Output[statustree.Verdict]
	status      *evaluating.Output[*statustree.Status]
}

func actedSince(at time.Time, of []thing) bool {
	return slices.ContainsFunc(of, func(n thing) bool {
		return slices.ContainsFunc(n.tendedBy().actuators, func(h Hook) bool { return h.(*Actuator).lastRan().ended.After(at) })
	})
}

func (t *tending) anActuatorFailed() bool {
	return slices.ContainsFunc(t.actuators, func(h Hook) bool { return h.(*Actuator).whyFailed() != "" })
}
