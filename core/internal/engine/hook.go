package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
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
	on() []trigger
	listensTo() []evaluating.Heard
	comesDue(ev occurrence.Observed) (j dispatch.Job, due bool)
	forTheDispatcher() *dispatch.Hook
	builds() bool
}

type flow[In input, Out output] struct {
	keptRuns
	g         *graph
	kind      runstatus.ElementKind
	turn      dispatch.Turn
	does      deed
	fails     problem.Problem
	pace      pace
	triggers  evaluating.Input[[]In]
	due       func(ev occurrence.Observed) (j dispatch.Job, due bool)
	sealed    *dispatch.Hook
	recorded  bool
	unawaited bool
}

type action[Out output] func(ctx context.Context, a *App, j dispatch.Job) (Out, error)

func (f *flow[In, Out]) inForce() bool {
	return slices.ContainsFunc(evaluating.Now(f.triggers), func(t In) bool { return t.inForce() })
}

func (f *flow[In, Out]) comesDue(ev occurrence.Observed) (dispatch.Job, bool) { return f.due(ev) }

func (f *flow[In, Out]) builds() bool { return f.turn == dispatch.Building }

func (f *flow[In, Out]) forTheDispatcher() *dispatch.Hook { return f.sealed }

func (f *flow[In, Out]) on() (all []trigger) {
	for _, t := range evaluating.Now(f.triggers) {
		if t.listensTo() == nil {
			all = append(all, trigger{t.wants(), f, func(ev occurrence.Observed) bool { return t.inForce() && t.hears(f.hook, ev) }})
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
	f.sealed = dispatch.NewHook(f.hook, way, func(ctx context.Context, j dispatch.Job) error { return f.acts(ctx, j, act) })
}

func (f *flow[In, Out]) acts(ctx context.Context, j dispatch.Job, act action[Out]) error {
	last, started := f.LastRun(), time.Now()
	if left := f.pace.left(last); left > 0 && !byHand(j) {
		j.Again(left)
		return nil
	}
	out, err := act(ctx, f.g.app, j)
	asked := out.asked()
	if asked != "" && last != nil && last.Occurrence == asked {
		return nil
	}
	did, failed := out.putOut(ctx, f.g)
	if err = errors.Join(err, failed); err != nil && f.pace.retryAfter > 0 {
		j.Again(f.pace.retryAfter)
	}
	if waitedInVain := errors.Is(err, dispatch.ErrHangs); f.recorded && !waitedInVain && (did || err != nil || f.failed()) {
		run := taskOutcome(started, time.Now(), err)
		run.Occurrence = asked
		f.record(run)
	}
	return err
}

type pace struct {
	atMostEvery time.Duration
	retryAfter  time.Duration
}

func (p pace) left(last *runstatus.Run) time.Duration {
	if p.atMostEvery == 0 || last == nil {
		return 0
	}
	return p.atMostEvery - time.Since(*last.FinishedAt)
}

type deed struct {
	name, short string
	atMost      time.Duration
}

func does(what string) deed { return deed{what, what, time.Minute} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

func (d deed) forAtMost(this time.Duration) deed {
	d.atMost = this
	return d
}

type output interface {
	toState | toOutside | toWhoListens
	asked() string
	whenStuck() string
	putOut(ctx context.Context, g *graph) (did bool, err error)
}

type toState struct{ change Mutation }

func (toState) asked() string     { return "" }
func (toState) whenStuck() string { return "it's stuck, and may be out of date" }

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

func (o toOutside) asked() string   { return o.request }
func (toOutside) whenStuck() string { return "it's stuck" }

func (o toOutside) putOut(ctx context.Context, g *graph) (did bool, err error) {
	if o.do == nil {
		return false, nil
	}
	return o.do(ctx, g.tell)
}

type keptRuns struct {
	hook string
	runs *archive.Archive[history.Entry]
}

func (k *keptRuns) Name() string { return k.hook }

func (k *keptRuns) LastRun() *runstatus.Run {
	if k.runs == nil {
		return nil
	}
	e, ok := k.runs.Newest(func(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) })
	if !ok {
		return nil
	}
	return &e.Run
}

func (k *keptRuns) open(run runstatus.Run) history.Entry {
	e, _ := k.runs.Newest(func(e history.Entry) bool {
		waited := run.QueuedAt != nil && e.QueuedAt != nil && e.QueuedAt.Equal(*run.QueuedAt)
		return e.FinishedAt == nil && (waited || run.OccurrenceID != "" && e.OccurrenceID == run.OccurrenceID)
	})
	return e
}

func (k *keptRuns) file(e history.Entry) (history.Entry, error) {
	e.Hook = k.hook
	if e.ID == "" {
		e.ID = k.open(e.Run).ID
	}
	if e.ID == "" {
		return k.runs.Append(e)
	}
	return e, k.runs.Change(e)
}

func (k *keptRuns) failed() bool {
	run := k.LastRun()
	return run != nil && run.Outcome == runstatus.OutcomeFailed
}

func taskOutcome(started, finished time.Time, err error) runstatus.Run {
	run := runstatus.Run{StartedAt: started, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess}
	if err != nil {
		run.Outcome = runstatus.OutcomeFailed
		run.Reason, run.ReasonSays = said.FromErr(err)
		run.Reason = words.Clip(run.Reason, words.LineCap)
	}
	return run
}

func byHand(j dispatch.Job) bool { return j.Why.Origin() == occurrence.Manual }

type toWhoListens struct {
	to []evaluating.Listener
	is occurrence.Observed
}

func (toWhoListens) asked() string     { return "" }
func (toWhoListens) whenStuck() string { return "it's stuck" }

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
