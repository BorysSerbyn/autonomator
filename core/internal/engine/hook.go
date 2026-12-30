package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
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
	mainloop.Hook
	inForce() bool
	on(stream string) []*trigger
	listensTo() []evaluating.Heard
	of() statustree.Node
	builds() bool
	hearsEachTick() bool
}

type flow[In input, Out output] struct {
	g         *graph
	node      statustree.Node
	failures  *whichFailed
	kind      runstatus.ElementKind
	turn      mainloop.Turn
	eachAlone bool
	wired     func() evaluating.Wiring
	does      deed
	fix       said.Text
	pace      pace
	last      lastRun
	triggers  evaluating.Input[[]In]
	act       action[Out]
}

type lastRun struct {
	ended time.Time
	asked string
}

type action[Out output] func(ctx context.Context, a *App, by mainloop.Fired) (Out, error)

func (f *flow[In, Out]) Name() string { return f.does.name }

func (f *flow[In, Out]) inForce() bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool { return t.inForce() })
}

func (f *flow[In, Out]) of() statustree.Node { return f.node }

func (f *flow[In, Out]) builds() bool { return f.turn == mainloop.Building }

func (f *flow[In, Out]) Way() mainloop.Way {
	return mainloop.Way{Turn: f.turn, AtMost: f.does.atMost, EachAlone: f.eachAlone}
}

func (f *flow[In, Out]) Step() int { return f.wired().Step }

func (f *flow[In, Out]) on(stream string) (all []*trigger) {
	for _, t := range evaluating.Now(f.triggers) {
		if t.listensTo() == nil && t.wants().stream == stream {
			all = append(all, &trigger{t.wants(), f, func(ev occurrence.Observed) bool { return t.inForce() && t.hears(f.Name(), ev) }})
		}
	}
	return all
}

func (f *flow[In, Out]) listensTo() (outputs []evaluating.Heard) {
	for _, t := range evaluating.Now(f.triggers) {
		if to := t.listensTo(); to != nil {
			outputs = append(outputs, to)
		}
	}
	return outputs
}

func (f *flow[In, Out]) Fire(ctx context.Context, by mainloop.Fired) error {
	if left := f.pace.left(f.last); left > 0 && !by.ByHand {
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
		f.record(asked, notSaidYet(err))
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
	blocks      bool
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

func (d deed) blockingWhenItFails() deed {
	d.blocks = true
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

type toWhoListens struct {
	to []evaluating.Listener
	is func() occurrence.Observed
}

func (toWhoListens) asked() string { return "" }

func (o toWhoListens) putOut(_ context.Context, g *graph) (did bool, err error) {
	pipes, others := apart(o.to)
	g.loop.GoesOnTo(pipes)
	if others = slices.DeleteFunc(others, func(h mainloop.Hook) bool { return !h.(Hook).inForce() }); len(others) > 0 {
		g.loop.PutsOut(o.is(), others)
	}
	return len(o.to) > 0, nil
}

func apart(listeners []evaluating.Listener) (pipes, others []mainloop.Hook) {
	for _, l := range listeners {
		if h := l.(Hook); h.Way().Turn == mainloop.Showing {
			pipes = append(pipes, h)
		} else {
			others = append(others, h)
		}
	}
	return pipes, others
}
