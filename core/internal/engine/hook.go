package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type (
	Sensor     = flow[fromOutside, toState]
	Automator  = flow[fromOutside, toOutside]
	Controller = flow[fromWithin, toState]
	Actuator   = flow[fromStateChange, toOutside]
	Evaluator  = flow[fromInput, toWhoListens]
	Reporter   = flow[fromOutput, toOutside]
)

type Hook interface {
	sequencer.Hook
	inForce() bool
	hearsOf() []sequencer.Topic
	alwaysHearsTheSame() bool
	takes(ev occurrence.Observed) bool
	of() statustree.Node
}

type flow[In input, Out output] struct {
	g        *graph
	node     statustree.Node
	failures *whichFailed
	needed   *ownValue[time.Time]
	kind     sequencer.Kind
	does     deed
	fix      said.Text
	pace     pace
	last     lastRun
	triggers evaluating.Input[[]In]
	told     []fromOutside
	outdated func() bool
	act      action[Out]
}

type lastRun struct {
	ended time.Time
	asked string
}

type action[Out output] func(ctx context.Context, a *App, by sequencer.Fired) (Out, error)

func (f *flow[In, Out]) Name() string { return f.does.name }

func (f *flow[In, Out]) inForce() bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool { return t.inForce() })
}

func (f *flow[In, Out]) of() statustree.Node { return f.node }

func (f *flow[In, Out]) Kind() sequencer.Kind { return f.kind }

func (f *flow[In, Out]) AtMost() time.Duration { return f.does.atMost }

func (f *flow[In, Out]) hearsOf() []sequencer.Topic {
	return append(topicsOf(evaluating.Now(f.triggers)), topicsOf(f.told)...)
}

func (f *flow[In, Out]) alwaysHearsTheSame() bool { return len(f.triggers.Triggers()) == 0 }

func topicsOf[In input](triggers []In) []sequencer.Topic {
	topics := make([]sequencer.Topic, len(triggers))
	for i, t := range triggers {
		topics[i] = t.wants().topic()
	}
	return topics
}

func (f *flow[In, Out]) Wants(ev sequencer.Event, again bool) bool {
	return f.kind == sequencer.Evaluator || anyWants(evaluating.Now(f.triggers), f.Name(), ev, again) || anyWants(f.told, f.Name(), ev, again)
}

func anyWants[In input](triggers []In, hook string, ev sequencer.Event, again bool) bool {
	return slices.ContainsFunc(triggers, func(t In) bool {
		return (ev.Type == justSubscribed || t.wants().isIn(ev)) && t.inForce() && t.hears(hook, ev) && (!again || t.takesOn() == nil)
	})
}

func (f *flow[In, Out]) takes(ev occurrence.Observed) bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool {
		return t.takesOn() != nil && t.wants().isIn(ev) && t.inForce() && t.hears(f.Name(), ev) && t.takesOn()(ev)
	})
}

func (f *flow[In, Out]) Fire(ctx context.Context, by sequencer.Fired) error {
	if left := f.pace.left(f.last); left > 0 && !f.isNeededSince(f.last.ended) {
		by.Again(left)
		return nil
	}
	out, err := f.act(ctx, f.g.app, by)
	asked := out.asked()
	if asked != "" && f.last.asked == asked {
		return nil
	}
	did, failed := out.putOut(ctx, f.g)
	if err = errors.Join(err, failed); err != nil && f.pace.retryAfter > 0 {
		by.Again(f.pace.retryAfter)
	}
	if f.failures != nil && (did || err != nil || f.whyFailed() != "") {
		f.record(asked, err)
	}
	return err
}

type pace struct {
	atMostEvery time.Duration
	retryAfter  time.Duration
}

func (p pace) left(last lastRun) time.Duration {
	if p.atMostEvery == 0 {
		return 0
	}
	return p.atMostEvery - time.Since(last.ended)
}

type deed struct {
	name, short string
	atMost      time.Duration
	inItsWords  bool
}

func does(what string) deed { return deed{name: what, short: what, atMost: time.Minute} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

func (d deed) forAtMost(this time.Duration) deed {
	d.atMost = this
	return d
}

func (d deed) stuckInItsThingsWords() deed {
	d.inItsWords = true
	return d
}

type output interface {
	toState | toOutside | toWhoListens
	asked() string
	putOut(ctx context.Context, g *graph) (did bool, err error)
}

type toState struct{ change Mutation }

func (toState) asked() string { return "" }

func (s toState) putOut(ctx context.Context, g *graph) (did bool, err error) {
	if s.change == nil {
		return false, nil
	}
	return true, g.writer.applyFor(ctx, s.change)
}

type toOutside struct {
	request string
	job     *dispatch.Job
}

func doing(does func(ctx context.Context) error) toOutside {
	return toOutside{job: dispatch.AtOnce(does)}
}

func (o toOutside) onceFor(request string) toOutside {
	o.request = request
	return o
}

func (o toOutside) asked() string { return o.request }

func (o toOutside) putOut(ctx context.Context, g *graph) (did bool, err error) {
	if o.job == nil {
		return false, nil
	}
	return true, g.disp.Take(ctx, *o.job)
}

func taskOutcome(started, finished time.Time, err error) runstatus.Run {
	run := runstatus.Run{StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}
	if err != nil {
		run.Outcome = runstatus.OutcomeFailed
		run.Reason, run.ReasonSays = reasonOf(err)
	}
	return run
}

func reasonOf(err error) (reason string, says said.Text) {
	reason, says = said.FromErr(err)
	return words.Clip(reason, words.LineCap), says
}

type toWhoListens struct{ put *sequencer.Event }

func (toWhoListens) asked() string { return "" }

func (o toWhoListens) putOut(ctx context.Context, g *graph) (did bool, err error) {
	if o.put == nil {
		return false, nil
	}
	g.sequencer.Takes(ctx, *o.put)
	return true, nil
}
