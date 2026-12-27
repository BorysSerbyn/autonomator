package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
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
	Reporter   = flow[fromSnapshot, toOutside]
)

type Hook interface {
	Name() string
	inForce() bool
	on() []trigger
	comesDue(evs []occurrence.Observed) (why []occurrence.Actual)
	forTheDispatcher() *dispatch.Hook
}

type flow[In input, Out output] struct {
	keptRuns
	g        *graph
	kind     runstatus.ElementKind
	does     deed
	fails    problem.Problem
	pace     pace
	triggers func() []In
	due      func(evs []occurrence.Observed) (why []occurrence.Actual)
	sealed   *dispatch.Hook
	recorded bool
}

type action[Out output] func(ctx context.Context, a *App, j dispatch.Job) (Out, error)

func (f *flow[In, Out]) inForce() bool {
	return slices.ContainsFunc(f.triggers(), func(t In) bool { return t.inForce() })
}

func (f *flow[In, Out]) comesDue(evs []occurrence.Observed) []occurrence.Actual { return f.due(evs) }

func (f *flow[In, Out]) forTheDispatcher() *dispatch.Hook { return f.sealed }

func (f *flow[In, Out]) on() (all []trigger) {
	for _, t := range f.triggers() {
		all = append(all, trigger{t.wants(), f, func(p push) []occurrence.Observed {
			if !t.takes(p) {
				return nil
			}
			return p.reaching(func(stream string, ev occurrence.Observed) bool { return t.hears(f.hook, stream, ev) && t.fires(ev) })
		}})
	}
	return all
}

func (f *flow[In, Out]) sealing(way func(why occurrence.Actual) dispatch.Way, act action[Out]) *flow[In, Out] {
	f.sealed = dispatch.NewHook(f.hook, way, func(ctx context.Context, j dispatch.Job) error { return f.acts(ctx, j, act) })
	return f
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
	if f.recorded && (did || err != nil || f.failed()) {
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
	says        string
	shows       func(moved bool) bool
}

func does(what string) deed { return deed{name: what, short: what} }

func (d deed) shortly(what string) deed {
	d.short = what
	return d
}

func (d deed) saying(event string) deed {
	d.says = event
	return d
}

func (d deed) shownWhen(shows func(moved bool) bool) deed {
	d.shows = shows
	return d
}

type output interface {
	toState | toOutside
	asked() string
	putOut(ctx context.Context, g *graph) (did bool, err error)
}

type toState struct{ change Mutation }

func (toState) asked() string { return "" }

func (s toState) putOut(_ context.Context, g *graph) (did bool, err error) {
	if s.change == nil {
		return false, nil
	}
	return true, g.writer.apply(s.change)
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

type news struct {
	notices []reporters.Notice
	lines   []string
}

func (g *graph) tell(n news) error {
	for _, line := range n.lines {
		logf("%s", line)
	}
	ms := make([]Mutation, len(n.notices))
	for i, notice := range n.notices {
		ms[i] = Notification{notice}
	}
	return g.writer.apply(ms...)
}

type keptRuns struct {
	hook string
	runs *archive.Archive[history.Entry]
}

func (k *keptRuns) Name() string { return k.hook }

func (k *keptRuns) LastRun() *runstatus.Run {
	e, ok := k.runs.Newest(func(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) })
	if !ok {
		return nil
	}
	return &e.Run
}

func (k *keptRuns) file(e history.Entry) (history.Entry, error) {
	e.Hook = k.hook
	if open, ok := k.runs.Newest(func(o history.Entry) bool { return o.FinishedAt == nil && o.OccurrenceID == e.OccurrenceID }); ok && e.ID == "" && e.OccurrenceID != "" {
		e.ID = open.ID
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
