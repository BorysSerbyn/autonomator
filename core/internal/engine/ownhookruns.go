package engine

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

type keepsRuns interface {
	Name() string
	file(e history.Entry) (history.Entry, error)
	failed() bool
	failure() *problem.Problem
}

func (g *graph) ended(h keepsRuns, started time.Time, did bool, err error) error {
	if did || err != nil || h.failed() {
		g.record(h, taskOutcome(started, time.Now(), err))
	}
	return err
}

func (g *graph) record(h keepsRuns, run runstatus.Run) {
	if err := g.loop.apply(&ranOwn{h, run}); err != nil {
		logf("%s: its run can't be recorded: %v", h.Name(), err)
	}
}

type ranOwn struct {
	hook keepsRuns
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
