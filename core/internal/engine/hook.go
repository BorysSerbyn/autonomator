package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type (
	Sensor     = flow[fromOutside, toState]
	Automator  = flow[fromOutside, toOutside]
	Controller = flow[fromStateChange, toState]
	Actuator   = flow[fromStateChange, toOutside]
	Evaluator  = flow[fromInput, toWhoListens]
	Reporter   = flow[fromOutput, toOutside]
)

type Hook interface {
	Name() string
	inForce() bool
	on(stream string) []*trigger
	listensTo() []evaluating.Heard
	comesDue(ev occurrence.Observed) (j dispatch.Job, due bool)
	forTheDispatcher() *dispatch.Hook
	builds() bool
}

type flow[In input, Out output] struct {
	g         *graph
	failures  *whichFailed
	kind      runstatus.ElementKind
	turn      dispatch.Turn
	does      deed
	fix       said.Text
	pace      pace
	last      lastRun
	triggers  evaluating.Input[[]In]
	due       func(ev occurrence.Observed) (j dispatch.Job, due bool)
	sealed    *dispatch.Hook
	unawaited bool
}

type lastRun struct {
	ended time.Time
	asked string
}

type action[Out output] func(ctx context.Context, a *App, j dispatch.Job) (Out, error)

func (f *flow[In, Out]) Name() string { return f.does.name }

func (f *flow[In, Out]) inForce() bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool { return t.inForce() })
}

func (f *flow[In, Out]) comesDue(ev occurrence.Observed) (dispatch.Job, bool) { return f.due(ev) }

func (f *flow[In, Out]) builds() bool { return f.turn == dispatch.Building }

func (f *flow[In, Out]) forTheDispatcher() *dispatch.Hook { return f.sealed }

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

func (f *flow[In, Out]) sealing(way func(why occurrence.Actual) dispatch.Way, act action[Out]) {
	f.sealed = dispatch.NewHook(f.Name(), way, func(ctx context.Context, j dispatch.Job) error { return f.acts(ctx, j, act) })
}

func (f *flow[In, Out]) acts(ctx context.Context, j dispatch.Job, act action[Out]) error {
	if left := f.pace.left(f.last); left > 0 && !byHand(j) {
		j.Again(left)
		return nil
	}
	out, err := act(ctx, f.g.app, j)
	asked := out.asked()
	if asked != "" && f.last.asked == asked {
		return nil
	}
	did, failed := out.putOut(ctx, f.g)
	if err = errors.Join(err, failed); err != nil && f.pace.retryAfter > 0 {
		j.Again(f.pace.retryAfter)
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
	do      func(ctx context.Context, tell func(news) error) (did bool, err error)
}

func (o toOutside) asked() string { return o.request }

func (o toOutside) putOut(ctx context.Context, g *graph) (did bool, err error) {
	if o.do == nil {
		return false, nil
	}
	return o.do(ctx, g.tell)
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

func byHand(j dispatch.Job) bool { return j.Why.Origin() == occurrence.Manual }

type toWhoListens struct {
	to []evaluating.Listener
	is occurrence.Observed
}

func (toWhoListens) asked() string { return "" }

func (o toWhoListens) putOut(ctx context.Context, g *graph) (did bool, err error) {
	jobs := make([]dispatch.Job, 0, len(o.to))
	for _, l := range o.to {
		if j, due := l.(Hook).comesDue(o.is); due {
			jobs = append(jobs, j)
		}
	}
	g.disp.SetOff(ctx, jobs...)
	return len(jobs) > 0, nil
}
