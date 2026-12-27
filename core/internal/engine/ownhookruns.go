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
	g.writer.mu.Lock()
	running := g.writer.running
	g.writer.mu.Unlock()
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

func runsInMemory(hook string) keptRuns {
	return keptRuns{hook, archive.InMemory(archive.Keep[history.Entry]{Newest: 3})}
}

func (f *flow[In, Out]) failure() *problem.Problem {
	if !f.failed() {
		return nil
	}
	p := f.fails
	p.What = said.T("can't " + f.hook + ": " + f.LastRun().Reason)
	return &p
}

func (f *flow[In, Out]) record(run runstatus.Run) {
	if err := f.g.writer.apply(&ranOwn{f, run}); err != nil {
		logf("%s: its run can't be recorded: %v", f.hook, err)
	}
}

type ranOwn struct {
	hook interface {
		failure() *problem.Problem
		file(e history.Entry) (history.Entry, error)
	}
	run runstatus.Run
}

func (c *ranOwn) apply(*graph) (effect, error) {
	was := c.hook.failure()
	_, err := c.hook.file(history.Entry{Run: c.run})
	if reflect.DeepEqual(was, c.hook.failure()) {
		return effect{}, err
	}
	return changed(), err
}
