package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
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

type deed struct {
	name, short string
	writes      []string
}

func does(what string) deed { return deed{name: what, short: what} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

func (d deed) onto(others ...statustree.Node) deed {
	for _, n := range others {
		d.writes = append(d.writes, n.Key())
	}
	return d
}

type elements struct {
	own     []element
	streams []*heldStream
}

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

type mutating func(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error)

func (g *graph) submitting(m mutating) Action {
	return func(ctx context.Context, d dispatch.Due, submit func(Changes) error) error {
		ms, err := m(ctx, g.app, d)
		return errors.Join(err, submit(Changes{Mutations: ms}))
	}
}

func (g *graph) sensor(of thing, d deed, hears wake, read mutating) *Hook {
	return owned(of, d, runstatus.Sensor, hears, newHook(d.name, hears, sensing, g.submitting(read)), said.Text{})
}

func (g *graph) controller(of thing, d deed, hears wake, decide mutating) *Hook {
	return owned(of, d, runstatus.Controller, hears, newHook(d.name, hears, controlling, g.submitting(decide)), said.Text{})
}

func (g *graph) actuator(of thing, d deed, hears wake, fix said.Text, p pace, act func(a *App) task) *Hook {
	h := newHook(d.name, hears, actuating, nil)
	h.pace, h.task = p, func() task { return act(g.app) }
	return owned(of, d, runstatus.Actuator, hears, h, fix)
}

func owned(of thing, d deed, kind runstatus.ElementKind, hears wake, h *Hook, fix said.Text) *Hook {
	of.tendedBy(element{Element: runstatus.Element{Kind: kind, Name: d.name, Short: d.short, WokenBy: hears.by, Writes: d.writes}, hook: h, fix: fix})
	return h
}
