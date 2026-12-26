package engine

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (f *flow[In, Out]) drawn() (is runstatus.Element, anElement bool) {
	is = runstatus.Element{Kind: f.kind, Name: f.does.name, Short: f.does.short}
	for _, t := range f.Triggers() {
		switch by := &is.WokenBy; {
		case !t.inForce() || t.Event == answers:
		case t.from == theState:
			by.Thing = t.Event
		case t.Stream == theClock:
			by.Schedule = t.Event
		default:
			by.Stream = t.Stream
		}
	}
	return is, f.kind != ""
}

func own[In input, Out output](g *graph, of thing, d deed, on []In, action func(ctx context.Context, a *App, d dispatch.Due) (Out, error)) *flow[In, Out] {
	f := &flow[In, Out]{keptRuns: runsInMemory(d.name), g: g, does: d, triggers: func() []In { return on }, action: action,
		fails: problem.Problem{Severity: problem.Attention, Quiet: true, PassesPause: true}}
	of.tendedBy().hooks = append(of.tendedBy().hooks, f)
	return f
}

func (g *graph) sensor[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) *Sensor {
	s := own(g, of, d, append([]fromOutside{first}, more...), read.of(of, d))
	s.kind = runstatus.Sensor
	of.tendedBy().sensors = append(of.tendedBy().sensors, s)
	return s
}

func (g *graph) check[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) {
	of.tendedBy().checker = g.sensor(of, d, read, first, more...)
}

func (g *graph) controller[T thing](of T, d deed, decide changing[T], first fromState, more ...fromState) *Controller {
	c := own(g, of, d, append([]fromState{first}, more...), decide.of(of, d))
	c.kind = runstatus.Controller
	return c
}

type acting func(a *App) task

type pace struct {
	atMostEvery time.Duration
	retryAfter  time.Duration
}

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, first fromState, more ...fromState) *Actuator {
	var h *Actuator
	h = own(g, of, d, append([]fromState{first}, more...), func(_ context.Context, a *App, due dispatch.Due) (toOutside, error) {
		last := h.LastRun()
		if last != nil && !byHand(due) {
			if left := p.atMostEvery - time.Since(*last.FinishedAt); left > 0 {
				due.Again(left)
				return toOutside{}, errNotNow
			}
		}
		t := act(a)
		if t.request != "" && last != nil && t.request == last.Occurrence {
			return toOutside{}, errNotNow
		}
		return toOutside{task: t}, nil
	})
	h.kind, h.retryAfter, h.fails = runstatus.Actuator, p.retryAfter, problem.Problem{Severity: problem.Error, PassesPause: true, Fix: fix}
	return h
}

type changing[T thing] func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error)

func (decide changing[T]) of(of T, d deed) func(ctx context.Context, a *App, due dispatch.Due) (toState, error) {
	return func(ctx context.Context, a *App, due dispatch.Due) (toState, error) {
		change, err := decide(ctx, a, due)
		if change == nil {
			return toState{}, err
		}
		return toState{&changeOf[T]{of, change, d.shows}}, err
	}
}

type ownChange[T thing] func(of T) (moved bool, err error)

type changeOf[T thing] struct {
	of     T
	change ownChange[T]
	shows  func(moved bool) bool
}

func (c *changeOf[T]) apply(*graph) (effect, error) {
	did, err := c.change.on(c.of)
	if c.shows != nil {
		did.shown = c.shows(did.shown)
	}
	return did, err
}

func (change ownChange[T]) on(of T) (effect, error) {
	moved, err := change(of)
	if !moved {
		return effect{}, err
	}
	return changed(of), err
}

type takesWhatsItsOwn interface {
	thing
	untaken() (what string, there bool)
}

func (g *graph) onceSettled(moved bool) bool { return moved && g.exists.Match() && !g.takingIn() }

func (g *graph) onceTakenIn(moved bool) bool { return moved && !g.takingIn() }

func (g *graph) takingIn() bool {
	return slices.ContainsFunc(g.exists.All(), func(n statustree.Node) bool {
		if again, ok := n.(interface{ toReadAgain() bool }); ok && again.toReadAgain() {
			return false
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

func (f *ownFile) Ready() bool { return f.takenIn() }

func (f *ownFile) takenIn() bool { return f.taken.Load() != nil }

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
	var taker *Controller
	waiting := func() bool {
		_, there := of.untaken()
		return there
	}
	hears := changeTo(from)
	hears.brings = func() bool { return waiting() || taker.failed() }
	taker = g.controller(of, d.shownWhen(func(bool) bool { return !g.takingIn() }), func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error) {
		if !waiting() {
			return nil, nil
		}
		return take(ctx, a, d)
	}, hears)
	of.tendedBy().taker = taker
}
