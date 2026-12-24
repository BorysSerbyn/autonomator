package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type thing interface {
	statustree.Node
	statustree.Tended
	ownsHooks
	keepsElements
	joined(g *graph)
	tend(g *graph)
}

type keepsElements interface {
	tendedBy(e element)
	holds(s *heldStream)
	streamsHeld() []*heldStream
}

type element struct {
	runstatus.Element
	hook *Hook
	fix  said.Text
}

type deed struct{ name, short string }

func does(what string) deed { return deed{name: what, short: what} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

type elements struct {
	g       *graph
	own     []element
	streams []*heldStream
}

func (es *elements) joined(g *graph) { es.g = g }

func (es *elements) tendedBy(e element) { es.own = append(es.own, e) }

func (es *elements) holds(s *heldStream) { es.streams = append(es.streams, s) }

func (es *elements) streamsHeld() []*heldStream { return es.streams }

func (es *elements) ownHooks() []*Hook {
	hooks := make([]*Hook, len(es.own))
	for i, e := range es.own {
		hooks[i] = e.hook
	}
	return hooks
}

func (es *elements) Elements() []runstatus.Element {
	inForce := make([]runstatus.Element, 0, len(es.own))
	for _, e := range es.own {
		if e.hook.inForce() {
			inForce = append(inForce, e.Element)
		}
	}
	return inForce
}

func (es *elements) TendingProblems() []problem.Problem {
	var out []problem.Problem
	for _, e := range es.own {
		if p := e.hook.failure(); p != nil && e.hook.inForce() {
			p.Severity, p.Quiet, p.PassesPause = problem.Attention, true, true
			if e.hook.flow.Out.Outside == Direct {
				p.Severity, p.Quiet, p.Fix = problem.Error, false, e.fix
			}
			out = append(out, *p)
		}
	}
	for _, s := range es.streams {
		if p := s.failure(); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

type ownChange[T thing] func(of T) (moved bool, err error)

type owned[T thing] struct {
	of     T
	change ownChange[T]
}

func (c *owned[T]) apply(*graph) (effect, error) {
	answered := answerOf(c.of)
	did, err := c.change.on(c.of)
	did.answered = len(did.nodes) > 0 && !same(answered, answerOf(c.of))
	return did, err
}

type swaysAnswers interface{ sways() any }

func answerOf(n statustree.Node) (answer struct {
	keys  []string
	sways any
}) {
	if i, ok := n.(existing.Implying); ok {
		for _, x := range i.Implies() {
			answer.keys = append(answer.keys, x.Key())
		}
		slices.Sort(answer.keys)
	}
	if s, ok := n.(swaysAnswers); ok {
		answer.sways = s.sways()
	}
	return answer
}

func (change ownChange[T]) on(of T) (effect, error) {
	moved, err := change(of)
	if !moved {
		return effect{}, err
	}
	return changed(of), err
}

type changing[T thing] func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error)

func (g *graph) submitting[T thing](of T, act changing[T]) Action {
	return func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		change, err := act(ctx, g.app, d)
		if change == nil {
			return err
		}
		return errors.Join(err, submit(Changes{Mutations: []Mutation{&owned[T]{of, change}}}))
	}
}

func (g *graph) sensor[T thing](of T, d deed, hears wake, read changing[T]) *Hook {
	return tending(of, d, runstatus.Sensor, hears, newHook(d.name, hears, sensing, g.submitting(of, read)), said.Text{})
}

func (g *graph) controller[T thing](of T, d deed, hears wake, decide changing[T]) *Hook {
	return tending(of, d, runstatus.Controller, hears, newHook(d.name, hears, controlling, g.submitting(of, decide)), said.Text{})
}

type takesWhatsItsOwn interface {
	thing
	untaken() (what string, there bool)
}

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, from thing, take changing[T]) {
	hears := changeTo(from)
	h := newHook(d.name, hears, controlling, g.submitting(of, func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error) {
		if _, there := of.untaken(); !there {
			return nil, nil
		}
		return take(ctx, a, d)
	}))
	h.takes = true
	tending(of, d, runstatus.Controller, hears, h, said.Text{})
}

func (g *graph) actuator(of thing, d deed, hears wake, fix said.Text, p pace, act func(a *App) task) *Hook {
	h := newHook(d.name, hears, actuating, nil)
	h.pace, h.task = p, func() task { return act(g.app) }
	return tending(of, d, runstatus.Actuator, hears, h, fix)
}

func tending(of thing, d deed, kind runstatus.ElementKind, hears wake, h *Hook, fix said.Text) *Hook {
	of.tendedBy(element{Element: runstatus.Element{Kind: kind, Name: d.name, Short: d.short, WokenBy: hears.by}, hook: h, fix: fix})
	return h
}
