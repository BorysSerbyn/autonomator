package engine

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (g *graph) run(ctx context.Context, hooks ...Hook) error {
	g.loop.mu.Lock()
	running := g.loop.running
	g.loop.mu.Unlock()
	dues := byHandNow(hooks)
	if running != nil {
		return running(ctx, dues)
	}
	var errs []error
	for i, h := range hooks {
		errs = append(errs, h.Act(ctx, dues[i]))
	}
	return errors.Join(errs...)
}

func byHandNow(hooks []Hook) []dispatch.Due {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name(), occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale, Parallel: true, Batch: true}
	}
	return dues
}

type appHookRuns struct {
	keptRuns
	g *graph
}

func (g *graph) runsOfHook(name string) appHookRuns {
	return appHookRuns{keptRuns{name, archive.InMemory(archive.Keep[history.Entry]{Newest: 3})}, g}
}

func (r *appHookRuns) failure() *problem.Problem {
	if !r.failed() {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + r.hook + ": " + r.LastRun().Reason), Severity: problem.Attention, Quiet: true, PassesPause: true}
}

func (r *appHookRuns) ended(started time.Time, did bool, err error) error {
	if did || err != nil || r.failed() {
		r.record(taskOutcome(started, time.Now(), err))
	}
	return err
}

func (r *appHookRuns) record(run runstatus.Run) {
	if err := r.g.loop.apply(&ranOwn{r, run}); err != nil {
		logf("%s: its run can't be recorded: %v", r.hook, err)
	}
}

type ranOwn struct {
	hook *appHookRuns
	run  runstatus.Run
}

func (c *ranOwn) apply(*graph) (effect, error) {
	was := c.hook.failure()
	_, err := c.hook.file(history.Entry{Run: c.run})
	if reflect.DeepEqual(was, c.hook.failure()) {
		return effect{}, err
	}
	return changed(), err
}
