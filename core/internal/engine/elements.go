package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (f *flow[In, Out]) inForceAs() evaluating.Input[*runstatus.Element] {
	only := evaluating.Each(f.triggers, func(ts []In) (each []evaluating.Input[bool]) {
		for _, t := range ts {
			each = append(each, t.only())
		}
		return each
	})
	return evaluating.Of2(f.triggers, only, func(ts []In, only []bool) *runstatus.Element {
		if !slices.Contains(only, true) {
			return nil
		}
		is := &runstatus.Element{Kind: f.kind, Name: f.does.name, Short: f.does.short}
		for i, t := range ts {
			if only[i] {
				t.shownAs(&is.WokenBy)
			}
		}
		return is
	})
}

func (f *flow[In, Out]) goes(of thing) evaluating.Input[hookGoes] {
	return evaluating.Of3(f.inForceAs(), &of.tendedBy().failed, &of.tendedBy().stuck, func(as *runstatus.Element, failed *failedHooks, stuck *[]string) hookGoes {
		why := failed.why(f.Name())
		switch {
		case isAmong(f.Name(), stuck) && f.does.inItsWords:
			return hookGoes{as: as}
		case isAmong(f.Name(), stuck):
			return hookGoes{as, f.stuck()}
		case as != nil && why != "":
			return hookGoes{as, f.failure(why)}
		}
		return hookGoes{as: as}
	})
}

func (f *flow[In, Out]) stuck() *problem.Problem {
	return &problem.Problem{What: said.T("it's stuck: it began to " + f.Name() + " more than " + settings.DurationText(f.does.atMost) + " ago and hasn't finished"),
		Fix: said.T("if the computer is asking you for something, such as to unlock the Keychain or keyring, answer it; if not, ", restartTheDaemon()), Severity: problem.Error, PassesPause: true}
}

var turnOf = map[runstatus.ElementKind]dispatch.Turn{runstatus.Sensor: dispatch.Anytime, runstatus.Controller: dispatch.Settling}

func own[In input, Out output](g *graph, of thing, kind runstatus.ElementKind, d deed, on []In, act action[Out]) *flow[In, Out] {
	f := &flow[In, Out]{g: g, failures: &of.tendedBy().failed, kind: kind, does: d, triggers: evaluating.Fixed(on)}
	f.due = func(ev occurrence.Observed) (dispatch.Job, bool) {
		if ev.Stream == string(stateChanges) {
			return dispatch.Job{Why: occurrence.Of(f.Name(), occurrence.OnEvent)}, true
		}
		return dispatch.Job{Why: occurrence.Of(f.Name(), occurrence.OnEvent, ev)}, true
	}
	var known bool
	if f.turn, known = turnOf[kind]; !known {
		f.turn = dispatch.Acting
	}
	of.tendedBy().hooks = append(of.tendedBy().hooks, f)
	f.sealing(func(why occurrence.Actual) dispatch.Way {
		return dispatch.Way{Turn: f.turn, Merges: true, Unawaited: f.unawaited, AtMost: f.does.atMost, OnlyIdle: !f.hearsEachTick() && slices.ContainsFunc(why.Observed(), func(ev occurrence.Observed) bool { return ev.Stream == theClock })}
	}, act)
	return f
}

func (g *graph) sensor[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) *Sensor {
	s := own(g, of, runstatus.Sensor, d, append([]fromOutside{first}, more...), read.of(of))
	of.tendedBy().sensors = append(of.tendedBy().sensors, s)
	return s
}

func (g *graph) check[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) {
	of.tendedBy().checker = g.sensor(of, d, read, first, more...)
}

func (f *flow[In, Out]) hearsEachTick() bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool { return t.wants() == wanted{stream: theClock} })
}

func (g *graph) controller[T thing](of T, d deed, decide deciding[T], first fromStateChange, more ...fromStateChange) *Controller {
	c := own(g, of, runstatus.Controller, d, append([]fromStateChange{first}, more...), decide.once().of(of))
	of.tendedBy().controllers = append(of.tendedBy().controllers, c)
	return c
}

func (g *graph) builder[T thing](of T, d deed, decide deciding[T], first fromStateChange, more ...fromStateChange) *Controller {
	c := g.controller(of, d, decide, first, more...)
	c.turn = dispatch.Building
	return c
}

type acting func(a *App) task

type task struct {
	first   *Actuator
	request string
	do      func(ctx context.Context) error
	noting  Mutation
}

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, first fromStateChange, more ...fromStateChange) *Actuator {
	h := own(g, of, runstatus.Actuator, d, append([]fromStateChange{first}, more...), func(ctx context.Context, a *App, _ dispatch.Job) (toOutside, error) {
		t := act(a)
		if t.first != nil {
			_ = g.runInTheirPace(ctx, t.first)
			t = act(a)
		}
		if t.noting != nil {
			return toOutside{t.request, func(_ context.Context, tell func(news) error) (bool, error) {
				return true, tell(news{noting: t.noting})
			}}, nil
		}
		if t.do == nil {
			return toOutside{request: t.request}, nil
		}
		return toOutside{t.request, func(ctx context.Context, _ func(news) error) (bool, error) { return true, t.do(ctx) }}, nil
	})
	h.pace, h.fix = p, fix
	of.tendedBy().actuators = append(of.tendedBy().actuators, h)
	return h
}

type changing[T thing] func(ctx context.Context, a *App, j dispatch.Job) (ownChange[T], error)

type tryAgain func(after time.Duration)

type deciding[T thing] func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error)

func (decide deciding[T]) once() changing[T] {
	return func(ctx context.Context, a *App, j dispatch.Job) (ownChange[T], error) {
		return decide(ctx, a, j.Again)
	}
}

func (decide changing[T]) of(of T) func(ctx context.Context, a *App, j dispatch.Job) (toState, error) {
	return func(ctx context.Context, a *App, j dispatch.Job) (toState, error) {
		change, err := decide(ctx, a, j)
		if change == nil {
			return toState{}, err
		}
		return toState{&changeOf[T]{of, change}}, err
	}
}

type ownChange[T thing] func(of T) error

type changeOf[T thing] struct {
	of     T
	change ownChange[T]
}

func (c *changeOf[T]) apply(*graph) error { return c.change(c.of) }

type takesWhatsItsOwn interface {
	thing
	toTakeIn() (what string, there bool)
}

type hasAFile interface {
	statustree.Node
	rewrote()
}

type ownFile struct{ taken value[fileTaken] }

type fileTaken struct {
	version string
	again   bool
	written bool
}

func (f *ownFile) TakenIn() bool { return f.taken.Load() != nil }

func (f *ownFile) differsFrom(there string) bool {
	was := f.taken.Load()
	return was == nil || was.again || was.version != there
}

func (f *ownFile) rewrote() {
	if was := f.taken.Load(); was != nil {
		f.taken.Store(&fileTaken{was.version, true, true})
	}
}

func (f *ownFile) rewritten(of thing) fromStateChange {
	return fromStateChange{part: of.Key(), brings: func(string) bool {
		is := f.taken.Load()
		return is != nil && is.written
	}}
}

func (f *ownFile) took(was *fileTaken, version string, again bool) {
	written := f.taken.Load() != was
	f.taken.Store(&fileTaken{version, again || written, written})
}

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, from thing, take deciding[T], rewritten ...fromStateChange) {
	var taker *Controller
	waiting := func() bool {
		_, there := of.toTakeIn()
		return there
	}
	hears := changeTo(from).bringing(func(string) bool { return waiting() || taker.whyFailed() != "" })
	taker = g.builder(of, d, func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error) {
		if !waiting() {
			return nil, nil
		}
		return take(ctx, a, again)
	}, hears, rewritten...)
}
