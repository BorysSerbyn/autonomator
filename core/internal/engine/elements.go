package engine

import (
	"context"
	"iter"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (f *flow[In, Out]) inForceAs() evaluating.Input[*runstatus.Element] {
	only := evaluating.Each(f.triggers, func(ts []In) (each []evaluating.Input[bool]) {
		for t := range thatShow(ts) {
			each = append(each, t.only())
		}
		return each
	})
	return evaluating.Of2(f.triggers, only, func(ts []In, only []bool) *runstatus.Element {
		if !slices.Contains(only, true) {
			return nil
		}
		is := &runstatus.Element{Kind: shownAs[f.kind], Name: f.does.name, Short: f.does.short}
		for t := range thatShow(ts) {
			if only[0] {
				t.shownAs(&is.WokenBy)
			}
			only = only[1:]
		}
		return is
	})
}

func thatShow[In input](triggers []In) iter.Seq[In] {
	return func(yield func(In) bool) {
		for _, t := range triggers {
			if t.shows() && !yield(t) {
				return
			}
		}
	}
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

var shownAs = map[sequencer.Kind]runstatus.ElementKind{sequencer.Sensor: runstatus.Sensor, sequencer.Builder: runstatus.Controller, sequencer.Controller: runstatus.Controller, sequencer.Unawaited: runstatus.Controller, sequencer.Actuator: runstatus.Actuator}

func own[In input, Out output](g *graph, of thing, kind sequencer.Kind, d deed, on []In, act action[Out]) *flow[In, Out] {
	f := &flow[In, Out]{g: g, node: of, failures: &of.tendedBy().failed, needed: &of.tendedBy().neededSince, kind: kind, does: d, triggers: evaluating.Fixed(on), act: act}
	t := of.tendedBy()
	t.hooks = append(t.hooks, f)
	return f
}

func (g *graph) sensor[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) *Sensor {
	s := own(g, of, sequencer.Sensor, d, append([]fromOutside{first}, more...), read.of(of))
	of.tendedBy().sensors = append(of.tendedBy().sensors, s)
	if first.Stream == theClock && first.Event != "" {
		looksWhenTold(s)
	}
	return s
}

func (g *graph) check[T thing](of T, d deed, read changing[T], first fromOutside, more ...fromOutside) *Sensor {
	s := g.sensor(of, d, read, first, more...).alsoHears(changedOutside.about(of.Key()), wasRefused.about(of.Key()), aCheck.about(of.Key())).outdatedWhile(func() bool { return !isChecked(of) })
	of.tendedBy().checker = s
	return s
}

func (g *graph) controller[T thing](of T, d deed, decide deciding[T], first isWithin, more ...isWithin) *Controller {
	return g.controls(of, sequencer.Controller, d, decide.once(), append([]isWithin{first}, more...)...)
}

func (g *graph) builder[T thing](of T, d deed, decide deciding[T], first isWithin, more ...isWithin) *Controller {
	return g.controls(of, sequencer.Builder, d, decide.once(), append([]isWithin{first}, more...)...)
}

func (g *graph) controls[T thing](of T, kind sequencer.Kind, d deed, decide changing[T], on ...isWithin) *Controller {
	hears := make([]fromWithin, len(on))
	for i, t := range on {
		hears[i] = t.within()
	}
	c := own(g, of, kind, d, hears, decide.of(of))
	of.tendedBy().controllers = append(of.tendedBy().controllers, c)
	return c
}

type acting func(a *App) toOutside

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, first fromStateChange, more ...fromStateChange) *Actuator {
	h := own(g, of, sequencer.Actuator, d, append([]fromStateChange{first}, more...), func(_ context.Context, a *App, _ sequencer.Fired) (toOutside, error) {
		return act(a), nil
	})
	h.pace, h.fix = p, fix
	of.tendedBy().actuators = append(of.tendedBy().actuators, h)
	return h
}

type changing[T thing] func(ctx context.Context, a *App, by sequencer.Fired) (ownChange[T], error)

type tryAgain func(after time.Duration)

type deciding[T thing] func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error)

func (decide deciding[T]) once() changing[T] {
	return func(ctx context.Context, a *App, by sequencer.Fired) (ownChange[T], error) {
		return decide(ctx, a, by.Again)
	}
}

func (decide changing[T]) of(of T) func(ctx context.Context, a *App, by sequencer.Fired) (toState, error) {
	return func(ctx context.Context, a *App, by sequencer.Fired) (toState, error) {
		change, err := decide(ctx, a, by)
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
	at      time.Time
}

func (f *ownFile) TakenIn() bool { return f.taken.Load() != nil }

func (f *ownFile) differsFrom(there string) bool {
	was := f.taken.Load()
	return was == nil || was.again || was.version != there
}

func (f *ownFile) rewrote() {
	if was := f.taken.Load(); was != nil {
		f.taken.Store(&fileTaken{was.version, true, true, was.at})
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
	f.taken.Store(&fileTaken{version, again || written, written, time.Now()})
}

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, from thing, take deciding[T], rewritten ...isWithin) {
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
