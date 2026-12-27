package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (f *flow[In, Out]) drawn() runstatus.Element {
	is := runstatus.Element{Kind: f.kind, Name: f.does.name, Short: f.does.short}
	for _, t := range f.triggers() {
		if t.inForce() {
			t.shownAs(&is.WokenBy)
		}
	}
	return is
}

var turnOf = map[runstatus.ElementKind]dispatch.Turn{runstatus.Controller: dispatch.Settling, runstatus.Actuator: dispatch.Acting, "": dispatch.Acting}

func own[In input, Out output](g *graph, of thing, d deed, on []In, action func(ctx context.Context, a *App, d dispatch.Due) (Out, error)) *flow[In, Out] {
	f := &flow[In, Out]{keptRuns: runsInMemory(d.name), g: g, does: d, triggers: func() []In { return on }, action: action, recorded: true,
		fails: problem.Problem{Severity: problem.Attention, Quiet: true, PassesPause: true}}
	f.comesDue = func(evs []occurrence.Observed, _ bool) []dispatch.Due {
		due := dispatch.Due{Occurrence: occurrence.Of(f.hook, occurrence.OnEvent, evs...), Staleness: dispatch.NeverStale, Parallel: true, Batch: true, OnlyIdle: evs[0].Stream == theClock, Turn: turnOf[f.kind]}
		if evs[0].Stream == stateChanges {
			due.Keeps = 1
		}
		return []dispatch.Due{due}
	}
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

func (g *graph) controller[T thing](of T, d deed, decide deciding[T], first fromStateChange, more ...fromStateChange) *Controller {
	c := own(g, of, d, append([]fromStateChange{first}, more...), decide.once().of(of, d))
	c.kind = runstatus.Controller
	return c
}

type acting func(a *App) task

type task struct {
	request string
	do      func(ctx context.Context) error
}

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, first fromStateChange, more ...fromStateChange) *Actuator {
	h := own(g, of, d, append([]fromStateChange{first}, more...), func(_ context.Context, a *App, _ dispatch.Due) (toOutside, error) {
		t := act(a)
		if t.do == nil {
			return toOutside{request: t.request}, nil
		}
		return toOutside{t.request, func(ctx context.Context, _ func(news) error) (bool, error) { return true, t.do(ctx) }}, nil
	})
	h.kind, h.pace, h.fails = runstatus.Actuator, p, problem.Problem{Severity: problem.Error, PassesPause: true, Fix: fix}
	return h
}

type changing[T thing] func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error)

type tryAgain func(after time.Duration)

type deciding[T thing] func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error)

func (decide deciding[T]) once() changing[T] {
	return func(ctx context.Context, a *App, d dispatch.Due) (ownChange[T], error) {
		return decide(ctx, a, d.Again)
	}
}

func (decide changing[T]) of(of T, d deed) func(ctx context.Context, a *App, due dispatch.Due) (toState, error) {
	return func(ctx context.Context, a *App, due dispatch.Due) (toState, error) {
		change, err := decide(ctx, a, due)
		if change == nil {
			return toState{}, err
		}
		return toState{&changeOf[T]{of, change, d}}, err
	}
}

type ownChange[T thing] func(of T) (moved bool, err error)

type changeOf[T thing] struct {
	of     T
	change ownChange[T]
	does   deed
}

func (c *changeOf[T]) apply(*graph) (effect, error) {
	did, err := c.change.on(c.of)
	if len(did.nodes) > 0 && c.does.says != "" {
		did.events = []string{c.does.says}
	}
	if n, is := any(c.of).(*appNode); is && len(did.nodes) > 0 && c.does.name == "make what should exist" {
		did.events = append(did.events, n.cameOrWent...)
	}
	if c.does.shows != nil {
		did.shown = c.does.shows(did.shown)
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
	toTakeIn() (what string, there bool)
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

func (f *ownFile) TakenIn() bool { return f.taken.Load() != nil }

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

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, from thing, take deciding[T]) {
	var taker *Controller
	waiting := func() bool {
		_, there := of.toTakeIn()
		return there
	}
	hears := changeTo(from)
	hears.brings = func(string) bool { return waiting() || taker.failed() }
	taker = g.controller(of, d, func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error) {
		if !waiting() {
			return nil, nil
		}
		return take(ctx, a, again)
	}, hears)
	of.tendedBy().taker = taker
}
