package engine

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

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

type element struct {
	keptRuns
	g        *graph
	does     deed
	triggers []Trigger
}

func (g *graph) element[W wake](d deed, wakes []W) element {
	e := element{keptRuns: newRuns(d.name), g: g, does: d}
	for _, w := range wakes {
		e.triggers = append(e.triggers, w.trigger())
	}
	return e
}

func (e *element) Triggers() []Trigger { return e.triggers }

func (e *element) failure() *problem.Problem {
	if !inForce(e.triggers) {
		return nil
	}
	return e.keptRuns.failure()
}

func (e *element) drawn(kind runstatus.ElementKind) *runstatus.Element {
	if !inForce(e.triggers) {
		return nil
	}
	drawn := &runstatus.Element{Kind: kind, Name: e.does.name, Short: e.does.short}
	for _, t := range e.triggers {
		switch by := &drawn.WokenBy; {
		case !t.inForce() || t.Event == answers:
		case t.Stream == theClock:
			by.Schedule = t.Event
		case t.Stream == stateChanges:
			by.Thing = t.Event
		default:
			by.Stream = t.Stream
		}
	}
	return drawn
}

type Sensor[T thing] struct {
	element
	of   T
	read changing[T]
}

func (s *Sensor[T]) inALoop() *runstatus.Element { return s.drawn(runstatus.Sensor) }

func (s *Sensor[T]) Act(ctx context.Context, d dispatch.Due) error {
	return s.change(ctx, d, s.of, s.read)
}

func (g *graph) sensor[T thing](of T, d deed, read changing[T], wakes ...wake) *Sensor[T] {
	s := &Sensor[T]{g.element(d, wakes), of, read}
	of.owned().owns(s)
	of.owned().sensors = append(of.owned().sensors, s)
	return s
}

func (g *graph) check[T thing](of T, d deed, read changing[T], wakes ...wake) {
	of.owned().checker = g.sensor(of, d, read, wakes...)
}

type Controller[T thing] struct {
	element
	of     T
	decide changing[T]
}

func (c *Controller[T]) inALoop() *runstatus.Element { return c.drawn(runstatus.Controller) }

func (c *Controller[T]) Act(ctx context.Context, d dispatch.Due) error {
	return c.change(ctx, d, c.of, c.decide)
}

func (g *graph) controller[T thing](of T, d deed, decide changing[T], wakes ...stateWake) *Controller[T] {
	c := &Controller[T]{g.element(d, wakes), of, decide}
	of.owned().owns(c)
	return c
}

type Actuator struct {
	element
	fix  said.Text
	pace pace
	act  acting
}

type acting func(a *App) task

type task struct {
	request string
	do      func(ctx context.Context) error
}

type pace struct {
	atMostEvery time.Duration
	retryAfter  time.Duration
}

func (a *Actuator) inALoop() *runstatus.Element { return a.drawn(runstatus.Actuator) }

func (a *Actuator) failure() *problem.Problem {
	p := a.element.failure()
	if p != nil {
		p.Severity, p.Quiet, p.Fix = problem.Error, false, a.fix
	}
	return p
}

func (a *Actuator) Act(ctx context.Context, d dispatch.Due) (err error) {
	last, started := a.LastRun(), time.Now()
	if last != nil && !byHand(d) {
		if left := a.pace.atMostEvery - started.Sub(*last.FinishedAt); left > 0 {
			d.Again(left)
			return nil
		}
	}
	t := a.act(a.g.app)
	answered := t.request != "" && last != nil && t.request == last.Occurrence
	if answered || t.do == nil && !a.failed() {
		return nil
	}
	if t.do != nil {
		err = t.do(ctx)
	}
	run := taskOutcome(started, time.Now(), err)
	run.Occurrence = t.request
	a.g.record(a, run)
	if err != nil && a.pace.retryAfter > 0 {
		d.Again(a.pace.retryAfter)
	}
	return err
}

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, wakes ...stateWake) *Actuator {
	a := &Actuator{g.element(d, wakes), fix, p, act}
	of.owned().owns(a)
	return a
}

type changing[T thing] func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error)

func (e *element) change[T thing](ctx context.Context, d dispatch.Due, of T, decide changing[T]) error {
	started := time.Now()
	change, err := decide(ctx, e.g.app, d)
	if change != nil {
		err = errors.Join(err, e.g.loop.apply(&owned[T]{of, change, e.does.shows}))
	}
	return e.g.ended(e, started, change != nil, err)
}

type ownChange[T thing] func(of T) (moved bool, err error)

type owned[T thing] struct {
	of     T
	change ownChange[T]
	shows  func(moved bool) bool
}

func (c *owned[T]) apply(*graph) (effect, error) {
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

type readsBeforeItShows interface{ unread() bool }

func (g *graph) onceSettled(moved bool) bool { return moved && g.exists.Match() && !g.takingIn() }

func (g *graph) onceTakenIn(moved bool) bool { return moved && !g.takingIn() }

func (g *graph) takingIn() bool {
	return slices.ContainsFunc(g.exists.All(), func(n statustree.Node) bool {
		if again, ok := n.(interface{ toReadAgain() bool }); ok && again.toReadAgain() {
			return false
		}
		if reads, ok := n.(readsBeforeItShows); ok && reads.unread() {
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
	var taker *Controller[T]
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
	of.owned().taker = taker
}
