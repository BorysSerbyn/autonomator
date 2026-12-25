package engine

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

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
	checkedBy(h *Hook)
	holds(s *heldStream)
	streamsHeld() []*heldStream
}

type element struct {
	runstatus.Element
	hook  *Hook
	fix   said.Text
	takes bool
}

type deed struct {
	name, short string
	shows       func(moved bool) bool
}

func does(what string) deed { return deed{name: what, short: what} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

func (d deed) shownWhen(shows func(moved bool) bool) deed {
	d.shows = shows
	return d
}

func (d deed) also(when string) deed {
	d.name, d.short = d.name+" "+when, d.short+" "+when
	return d
}

func (d deed) drawn(kind runstatus.ElementKind, hears wake) runstatus.Element {
	return runstatus.Element{Kind: kind, Name: d.name, Short: d.short, WokenBy: hears.by}
}

type elements struct {
	g       *graph
	own     []element
	streams []*heldStream
	checker *Hook
}

func (es *elements) joined(g *graph) { es.g = g }

func (es *elements) tendedBy(e element) { es.own = append(es.own, e) }

func (es *elements) checkedBy(h *Hook) { es.checker = h }

func (es *elements) holds(s *heldStream) { es.streams = append(es.streams, s) }

func (es *elements) streamsHeld() []*heldStream { return es.streams }

func (es *elements) ownHooks() []*Hook {
	hooks := make([]*Hook, len(es.own))
	for i, e := range es.own {
		hooks[i] = e.hook
	}
	return hooks
}

func (es *elements) ownHook(name string) *Hook {
	for _, e := range es.own {
		if e.hook.Name == name {
			return e.hook
		}
	}
	return nil
}

func (es *elements) takers() []*Hook {
	var hooks []*Hook
	for _, e := range es.own {
		if e.takes {
			hooks = append(hooks, e.hook)
		}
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
	did.answered = len(did.nodes) > 0 && !slices.Equal(answered, answerOf(c.of))
	return did, err
}

func answerOf(n statustree.Node) (keys []string) {
	if i, ok := n.(existing.Implying); ok {
		for _, x := range i.Implies() {
			keys = append(keys, x.Key())
		}
		slices.Sort(keys)
	}
	return keys
}

func (change ownChange[T]) on(of T) (effect, error) {
	moved, err := change(of)
	if !moved {
		return effect{}, err
	}
	return changed(of), err
}

type shownWhen struct {
	Mutation
	shows func(moved bool) bool
}

func (c shownWhen) apply(g *graph) (effect, error) {
	did, err := c.Mutation.apply(g)
	did.shown = c.shows(did.shown)
	return did, err
}

type changing[T thing] func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error)

func (g *graph) submitting[T thing](of T, d deed, act changing[T]) Action {
	return func(ctx context.Context, due dispatch.Due, submit func(Changes) error) error {
		change, err := act(ctx, g.app, due)
		if change == nil {
			return err
		}
		var m Mutation = &owned[T]{of, change}
		if d.shows != nil {
			m = shownWhen{m, d.shows}
		}
		return errors.Join(err, submit(Changes{Mutations: []Mutation{m}}))
	}
}

func (g *graph) sensor[T thing](of T, d deed, hears wake, read changing[T]) *Hook {
	return tending(of, d, runstatus.Sensor, hears, newHook(d.name, hears, sensing, g.submitting(of, d, read)), said.Text{})
}

func (g *graph) check[T thing](of T, d deed, regularly wake, read changing[T]) {
	of.checkedBy(g.sensor(of, d, regularly, read))
}

func (g *graph) controller[T thing](of T, d deed, hears wake, decide changing[T]) *Hook {
	return tending(of, d, runstatus.Controller, hears, newHook(d.name, hears, controlling, g.submitting(of, d, decide)), said.Text{})
}

type takesWhatsItsOwn interface {
	thing
	untaken() (what string, there bool)
	takers() []*Hook
}

func (g *graph) onceSettled(moved bool) bool { return moved && g.exists.Match() && !g.takingIn() }

func (g *graph) onceTakenIn(moved bool) bool { return moved && !g.takingIn() }

func (g *graph) takingIn() bool {
	return slices.ContainsFunc(g.exists.All(), func(n statustree.Node) bool {
		if again, ok := n.(interface{ toReadAgain() bool }); ok && again.toReadAgain() {
			return false
		}
		if checked, ok := n.(interface{ unchecked() error }); ok && checked.unchecked() != nil {
			return true
		}
		taker, ok := n.(takesWhatsItsOwn)
		if !ok {
			return false
		}
		_, there := taker.untaken()
		return there
	})
}

type hasAFile interface {
	statustree.Node
	written() (moved bool)
}

type ownFile struct{ taken atomic.Pointer[fileTaken] }

type fileTaken struct {
	version string
	again   bool
}

func (f *ownFile) Ready() bool { return f.taken.Load() != nil }

func (f *ownFile) differsFrom(there string) bool {
	was := f.taken.Load()
	return was == nil || was.again || was.version != there
}

func (f *ownFile) toReadAgain() bool {
	was := f.taken.Load()
	return was != nil && was.again
}

func (f *ownFile) written() (moved bool) {
	if was := f.taken.Load(); was != nil {
		f.taken.Store(&fileTaken{was.version, true})
	}
	return false
}

func (f *ownFile) took(was *fileTaken, version string, again bool) (first bool) {
	return f.taken.Swap(&fileTaken{version, again || f.taken.Load() != was}) == nil
}

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, from thing, take changing[T]) {
	hears, waiting := changeTo(from), func() bool {
		_, there := of.untaken()
		return there
	}
	d = d.shownWhen(func(bool) bool { return !g.takingIn() })
	h := newHook(d.name, hears, controlling, g.submitting(of, d, func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error) {
		if !waiting() {
			return nil, nil
		}
		return take(ctx, a, d)
	}))
	h.needed = waiting
	of.tendedBy(element{Element: d.drawn(runstatus.Controller, hears), hook: h, takes: true})
}

func (g *graph) actuator(of thing, d deed, hears wake, fix said.Text, p pace, act func(a *App) task) *Hook {
	h := newHook(d.name, hears, actuating, nil)
	h.pace, h.task = p, func() task { return act(g.app) }
	return tending(of, d, runstatus.Actuator, hears, h, fix)
}

func tending(of thing, d deed, kind runstatus.ElementKind, hears wake, h *Hook, fix said.Text) *Hook {
	of.tendedBy(element{Element: d.drawn(kind, hears), hook: h, fix: fix})
	return h
}
