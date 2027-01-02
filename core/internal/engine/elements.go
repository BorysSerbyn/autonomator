package engine

import (
	"context"
	"iter"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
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
	return evaluating.Of3(f.inForceAs(), &of.tendedBy().failed, &of.tendedBy().stuck, func(as *runstatus.Element, failed *failedHooks, stuck *stuckHooks) hookGoes {
		why := failed.why(f.Name())
		past := stuck.past(f.Name())
		switch {
		case past > 0 && f.does.inItsWords:
			return hookGoes{as: as}
		case past > 0:
			return hookGoes{as, f.stuck(past)}
		case as != nil && why != "":
			return hookGoes{as, f.failure(why)}
		}
		return hookGoes{as: as}
	})
}

func (f *flow[In, Out]) stuck(past time.Duration) *problem.Problem {
	return &problem.Problem{What: said.T("it's stuck: it began to " + f.Name() + " more than " + settings.DurationText(past) + " ago and hasn't finished"),
		Fix: said.T("if the computer is asking you for something, such as to unlock the Keychain or keyring, answer it; if not, ", restartTheDaemon()), Severity: problem.Error, PassesPause: true}
}

var shownAs = map[sequencer.Kind]runstatus.ElementKind{sequencer.Sensor: runstatus.Sensor, sequencer.Builder: runstatus.Controller, sequencer.Controller: runstatus.Controller, sequencer.Unawaited: runstatus.Controller, sequencer.Actuator: runstatus.Actuator}

func own[In input, Out output](g *graph, of thing, kind sequencer.Kind, d deed, on []In, act action[Out]) *flow[In, Out] {
	f := &flow[In, Out]{g: g, node: of, failures: &of.tendedBy().failed, needed: &of.tendedBy().neededSince, kind: kind, does: d, triggers: evaluating.Fixed(on), act: act}
	t := of.tendedBy()
	t.hooks = append(t.hooks, f)
	return f
}

func (g *graph) sensor[T thing](of T, d deed, read changing[T], on ...fromOutside) *Sensor {
	s := own(g, of, sequencer.Sensor, d, on, read.of(of))
	of.tendedBy().sensors = append(of.tendedBy().sensors, s)
	return s
}

func (g *graph) controller[T thing](of T, d deed, decide deciding[T], on isWithin) *Controller {
	return g.controls(of, sequencer.Controller, d, decide.once(), on)
}

func (g *graph) builder[T thing](of T, d deed, decide deciding[T], on isWithin) *Controller {
	return g.controls(of, sequencer.Builder, d, decide.once(), on)
}

func (g *graph) controls[T thing](of T, kind sequencer.Kind, d deed, decide changing[T], on isWithin) *Controller {
	c := own(g, of, kind, d, []fromWithin{on.within()}, decide.of(of))
	of.tendedBy().controllers = append(of.tendedBy().controllers, c)
	return c
}

type acting func(a *App) toOutside

func (g *graph) actuator(of thing, d deed, fix said.Text, p pace, act acting, on fromStateChange) *Actuator {
	h := own(g, of, sequencer.Actuator, d, []fromStateChange{on}, func(_ context.Context, a *App, _ sequencer.Fired) (toOutside, error) {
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
		return toState{&hooksOwn[T]{of, change}}, err
	}
}

type ownChange[T thing] func(w state.Write, of T) error

type changeOf[T thing] struct {
	of     T
	change ownChange[T]
}

func (c *changeOf[T]) apply(w state.Write, _ *graph) error { return c.change(w, c.of) }

type hooksOwn[T thing] changeOf[T]

func (c *hooksOwn[T]) apply(w state.Write, _ *graph) error {
	change := func() error { return c.change(w, c.of) }
	if c.of.Key() == theAppsKey {
		return change()
	}
	return w.By(c.of.Key(), change)
}

type takesWhatsItsOwn interface {
	thing
	toTakeIn() (what string, there bool)
}

type hasAFile interface {
	statustree.Node
	rewrote(state.Write)
	itsWrites() *state.NamedValue[int]
}

type ownFile struct {
	taken  state.Value[fileTaken]
	writes state.NamedValue[int]
}

type fileTaken struct {
	version string
	writes  int
	again   bool
	at      time.Time
}

func (f *ownFile) TakenIn() bool { return f.taken.Load() != nil }

func (f *ownFile) differsFrom(there string) bool {
	return f.isToTakeAgain() || f.taken.Load().version != there
}

func (f *ownFile) isToTakeAgain() bool {
	was := f.taken.Load()
	return was == nil || was.again || was.writes != f.written()
}

func (f *ownFile) written() int {
	if is := f.writes.Load(); is != nil {
		return *is
	}
	return 0
}

func (f *ownFile) itsWrites() *state.NamedValue[int] { return &f.writes }

func (f *ownFile) rewrote(w state.Write) { _ = f.writes.Holds(w, f.written()+1) }

func (f *ownFile) took(w state.Write, version string, writes int, again bool) {
	f.taken.Store(w, &fileTaken{version, writes, again, time.Now()})
}

func (g *graph) taker[T takesWhatsItsOwn](of T, d deed, take deciding[T], hears fromStateChange) {
	g.builder(of, d, func(ctx context.Context, a *App, again tryAgain) (ownChange[T], error) {
		if _, there := of.toTakeIn(); !there {
			return nil, nil
		}
		return take(ctx, a, again)
	}, hears)
}
