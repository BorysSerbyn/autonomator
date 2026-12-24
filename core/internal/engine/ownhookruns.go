package engine

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) runOwn(ctx context.Context, h *Hook, d dispatch.Due) error {
	r := &ownRun{g: g, flow: h.flow, started: time.Now()}
	err := r.ran(h.action()(ctx, d, r.submit))
	if r.submitted || err != nil || h.failed() {
		if err := g.loop.apply(&ranOwn{hook: h, run: taskOutcome(r.started, time.Now(), err)}); err != nil {
			logf("%s: its run can't be recorded: %v", h.Name, err)
		}
	}
	return err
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
	started   time.Time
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
