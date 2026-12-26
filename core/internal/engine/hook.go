package engine

import (
	"context"
	"errors"
	"iter"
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
	Controller = flow[fromState, toState]
	Actuator   = flow[fromState, toOutside]
	Reporter   = flow[fromSignal, toOutside]
)

type Hook interface {
	Name() string
	Triggers() []Trigger
	Act(ctx context.Context, d dispatch.Due) error
}

type flow[In input, Out output] struct {
	keptRuns
	g          *graph
	kind       runstatus.ElementKind
	does       deed
	fails      problem.Problem
	retryAfter time.Duration
	triggers   func() []In
	action     func(ctx context.Context, a *App, d dispatch.Due) (Out, error)
}

func (f *flow[In, Out]) Triggers() []Trigger {
	var out []Trigger
	for _, t := range f.triggers() {
		out = append(out, t.trigger())
	}
	return out
}

var errNotNow = errors.New("not now")

func (f *flow[In, Out]) Act(ctx context.Context, d dispatch.Due) error {
	started := time.Now()
	out, err := f.action(ctx, f.g.app, d)
	if errors.Is(err, errNotNow) {
		return nil
	}
	did, failed := out.putOut(ctx, f.g, d)
	if err = errors.Join(err, failed); err != nil && f.retryAfter > 0 {
		d.Again(f.retryAfter)
	}
	if !did.recorded && (did.something || err != nil || f.failed()) {
		run := taskOutcome(started, time.Now(), err)
		run.Occurrence = did.asked
		f.record(run)
	}
	return err
}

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

type output interface {
	toState | toOutside
	putOut(ctx context.Context, g *graph, d dispatch.Due) (done, error)
}

type done struct {
	something bool
	asked     string
	recorded  bool
}

type toState struct{ change Mutation }

func (s toState) putOut(_ context.Context, g *graph, _ dispatch.Due) (done, error) {
	if s.change == nil {
		return done{}, nil
	}
	return done{something: true}, g.loop.apply(s.change)
}

type toOutside struct {
	task
	tells iter.Seq[news]
	work  ownWork
}

type ownWork interface {
	carriesOut(ctx context.Context, d dispatch.Due) error
}

type news struct {
	notices []reporters.Notice
	lines   []string
}

type task struct {
	request string
	do      func(ctx context.Context) error
}

func (o toOutside) putOut(ctx context.Context, g *graph, d dispatch.Due) (done, error) {
	switch {
	case o.work != nil:
		return done{recorded: true}, o.work.carriesOut(ctx, d)
	case o.tells != nil:
		return g.tell(o.tells)
	case o.do != nil:
		return done{something: true, asked: o.request}, o.do(ctx)
	}
	return done{asked: o.request}, nil
}

func (g *graph) tell(all iter.Seq[news]) (did done, err error) {
	for n := range all {
		did.something = did.something || len(n.lines)+len(n.notices) > 0
		for _, line := range n.lines {
			logf("%s", line)
		}
		ms := make([]Mutation, len(n.notices))
		for i, notice := range n.notices {
			ms[i] = Notification{notice}
		}
		if err := g.loop.apply(ms...); err != nil {
			return did, err
		}
	}
	return did, nil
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
