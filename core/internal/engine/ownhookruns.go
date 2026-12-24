package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) runOwn(ctx context.Context, h *Hook, d dispatch.Due) error {
	r := &ownRun{g: g, flow: h.flow}
	started := time.Now()
	t, wait := h.paced(d, started, r.submit)
	if wait > 0 {
		d.Again(wait)
		return nil
	}
	var err error
	if t.do != nil {
		err = r.ran(t.do(ctx))
	}
	acted := t.do != nil && h.flow.Out.Outside == Direct
	if acted || r.submitted || err != nil || h.failed() {
		run := taskOutcome(started, time.Now(), err)
		run.Occurrence = t.asked
		if err := g.loop.apply(&ranOwn{hook: h, run: run}); err != nil {
			logf("%s: its run can't be recorded: %v", h.Name, err)
		}
	}
	if err != nil && h.pace.retryAfter > 0 {
		d.Again(h.pace.retryAfter)
	}
	return err
}

func (h *Hook) paced(d dispatch.Due, now time.Time, submit func(Changes) error) (t task, wait time.Duration) {
	if h.task == nil {
		return task{do: func(ctx context.Context) error { return h.act(ctx, d, submit) }}, 0
	}
	last := h.LastRun()
	if last == nil {
		return h.task(), 0
	}
	since := now.Sub(*last.FinishedAt)
	if since < h.pace.atMostEvery && !byHand(d) {
		return task{}, h.pace.atMostEvery - since
	}
	t = h.task()
	switch askedAgain := t.asked != "" && t.asked == last.Occurrence; {
	case askedAgain && last.Outcome == runstatus.OutcomeFailed && !byHand(d):
		return t, h.pace.retryAfter - since
	case askedAgain && last.Outcome == runstatus.OutcomeSuccess && h.pace.once:
		return task{}, 0
	}
	return t, 0
}

type ranOwn struct {
	hook *Hook
	run  runstatus.Run
}

func (c *ranOwn) apply(*graph) (effect, error) {
	var did effect
	if c.hook.failed() || c.run.Outcome == runstatus.OutcomeFailed {
		did = changed()
	}
	_, err := c.hook.file(history.Entry{Run: c.run})
	return did, err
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
