package engine

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func byHandNow(hooks []*Hook) []dispatch.Due {
	dues := make([]dispatch.Due, len(hooks))
	for i, h := range hooks {
		dues[i] = dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale, Parallel: true, Batch: true}
	}
	return dues
}

func (g *graph) run(ctx context.Context, hooks ...*Hook) error {
	g.loop.mu.Lock()
	running := g.loop.running
	g.loop.mu.Unlock()
	dues := byHandNow(hooks)
	if running != nil {
		return running(ctx, dues)
	}
	var errs []error
	for i, h := range hooks {
		errs = append(errs, g.runOwn(ctx, h, dues[i]))
	}
	return errors.Join(errs...)
}

func (g *graph) runOwn(ctx context.Context, h *Hook, d dispatch.Due) error {
	if h.task != nil {
		return g.actuate(ctx, h, d)
	}
	r, started := &ownRun{g: g, flow: h.flow}, time.Now()
	err := r.ran(h.act(ctx, d, r.submit))
	if r.submitted || err != nil || h.failed() {
		g.recordOwn(h, taskOutcome(started, time.Now(), err))
	}
	return err
}

func (g *graph) actuate(ctx context.Context, h *Hook, d dispatch.Due) error {
	last, started := h.LastRun(), time.Now()
	if last != nil && !byHand(d) {
		if left := h.pace.atMostEvery - started.Sub(*last.FinishedAt); left > 0 {
			d.Again(left)
			return nil
		}
	}
	t := h.task()
	answered := t.request != "" && last != nil && t.request == last.Occurrence
	if answered || t.do == nil && !h.failed() {
		return nil
	}
	var err error
	if t.do != nil {
		err = t.do(ctx)
	}
	run := taskOutcome(started, time.Now(), err)
	run.Occurrence = t.request
	g.recordOwn(h, run)
	if err != nil && h.pace.retryAfter > 0 {
		d.Again(h.pace.retryAfter)
	}
	return err
}

func (g *graph) recordOwn(h *Hook, run runstatus.Run) {
	if err := g.loop.apply(&ranOwn{hook: h, run: run}); err != nil {
		logf("%s: its run can't be recorded: %v", h.Name, err)
	}
}

type ranOwn struct {
	hook *Hook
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

type ownRun struct {
	g         *graph
	flow      *Flow
	mu        sync.Mutex
	submitted bool
	broke     error
}

func (r *ownRun) submit(c Changes) error {
	if c.empty() {
		return nil
	}
	err := r.g.loop.submit(r.flow, c)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.submitted = r.submitted || err == nil
	if errors.Is(err, errBrokeItsFlow) {
		r.broke = errors.Join(r.broke, err)
	}
	return err
}

func (r *ownRun) ran(err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return errors.Join(err, r.broke)
}
