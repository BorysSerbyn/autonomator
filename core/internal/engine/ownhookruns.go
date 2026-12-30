package engine

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (g *graph) run(ctx context.Context, hooks ...Hook) error {
	return g.asksFor(ctx, hooks...)(ctx)
}

func (g *graph) runInTheirPace(ctx context.Context, hooks ...Hook) error {
	jobs := make([]dispatch.Job, len(hooks))
	for i, h := range hooks {
		jobs[i] = dispatch.Job{Why: occurrence.Of(h.Name(), occurrence.OnEvent), InItsPace: true}
	}
	return g.awaits(ctx, jobs)(ctx)
}

func (g *graph) asksFor(ctx context.Context, hooks ...Hook) (ran func(ctx context.Context) error) {
	return g.awaits(ctx, byHandNow(hooks...))
}

func (g *graph) awaits(ctx context.Context, jobs []dispatch.Job) (ran func(ctx context.Context) error) {
	ended := g.disp.Awaiting(ctx, jobs...)
	return func(ctx context.Context) error { return errors.Join(ended(ctx), g.disp.OnceBuilt(ctx)) }
}

func byHandNow(hooks ...Hook) []dispatch.Job {
	jobs := make([]dispatch.Job, len(hooks))
	for i, h := range hooks {
		jobs[i] = dispatch.Job{Why: occurrence.Of(h.Name(), occurrence.Manual)}
	}
	return jobs
}

type whichFailed struct{ namedValue[failedHooks] }

type failedHooks map[string]string

func (f *failedHooks) why(hook string) string {
	if f == nil {
		return ""
	}
	return (*f)[hook]
}

func (w *whichFailed) ran(hook, failed string) {
	was := w.Load()
	if was.why(hook) == failed {
		return
	}
	is := failedHooks{}
	if was != nil {
		maps.Copy(is, *was)
	}
	if is[hook] = failed; failed == "" {
		delete(is, hook)
	}
	w.Store(&is)
}

func (f *flow[In, Out]) whyFailed() string { return f.failures.Load().why(f.Name()) }

func (f *flow[In, Out]) failure(why string) *problem.Problem {
	is := &problem.Problem{What: said.T("can't " + f.Name() + ": " + why), Severity: problem.Attention, Quiet: true, PassesPause: true}
	if f.kind == runstatus.Actuator {
		is.Severity, is.Quiet, is.Fix = problem.Error, false, f.fix
	}
	return is
}

func (f *flow[In, Out]) record(asked string, failed error) {
	run := &ranOwn[In, Out]{hook: f, run: lastRun{time.Now(), asked}}
	if failed != nil {
		run.failed, _ = reasonOf(failed)
	}
	if err := f.g.writer.apply(run); err != nil {
		logf("%s: its run can't be recorded: %v", f.Name(), err)
	}
}

type ranOwn[In input, Out output] struct {
	hook   *flow[In, Out]
	run    lastRun
	failed string
}

func (c *ranOwn[In, Out]) apply(*graph) error {
	c.hook.last = c.run
	c.hook.failures.ran(c.hook.Name(), c.failed)
	return nil
}
