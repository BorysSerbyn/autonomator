package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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
	hook *Hook
	fix  said.Text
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

func (es *elements) Elements() []string {
	var names []string
	for _, h := range es.ownHooks() {
		if h.inForce() {
			names = append(names, h.Name)
		}
	}
	slices.Sort(names)
	return names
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

func (g *graph) sensor(of thing, name string, hears wake, read mutating) *Hook {
	return owned(of, newHook(name, hears, sensing, g.submitting(read)), said.Text{})
}

func (g *graph) controller(of thing, name string, hears wake, decide mutating) *Hook {
	return owned(of, newHook(name, hears, controlling, g.submitting(decide)), said.Text{})
}

type acting func(ctx context.Context, a *App, d dispatch.Due) error

func (g *graph) actuator(of thing, name string, hears wake, fix said.Text, act acting) *Hook {
	return owned(of, newHook(name, hears, actuating, func(ctx context.Context, d dispatch.Due, _ func(Changes) error) error {
		return act(ctx, g.app, d)
	}), fix)
}

func owned(of thing, h *Hook, fix said.Text) *Hook {
	of.tendedBy(element{h, fix})
	return h
}

func retriedAfter(wait time.Duration, asked func() any, act acting) acting {
	var last struct {
		asked  any
		at     time.Time
		failed error
	}
	return func(ctx context.Context, a *App, d dispatch.Due) error {
		now, asks := time.Now(), asked()
		if left := last.at.Add(wait).Sub(now); last.failed != nil && asks == last.asked && left > 0 && !byHand(d) {
			d.Again(left)
			return last.failed
		}
		last.asked, last.at, last.failed = asks, now, act(ctx, a, d)
		if last.failed != nil {
			d.Again(wait)
		}
		return last.failed
	}
}
