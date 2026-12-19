package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Hook struct {
	Name  string
	parts atomic.Pointer[hookParts]
	last  atomic.Pointer[runstatus.Run]
	marks atomic.Pointer[clock.Marks]
	mu    sync.Mutex
	halt  context.CancelCauseFunc
	ended chan struct{}
}

type hookParts struct {
	trigger Trigger
	action  Runner
	queued  bool
}

func newHook(name string, t Trigger, action Runner, queued bool) *Hook {
	h := &Hook{Name: name}
	h.swap(t, action, queued)
	return h
}

func (h *Hook) swap(t Trigger, action Runner, queued bool) {
	h.parts.Store(&hookParts{trigger: t, action: action, queued: queued})
}

func (h *Hook) Trigger() Trigger { return h.parts.Load().trigger }

func (h *Hook) Queued() bool { return h.parts.Load().queued }

func (h *Hook) action() Runner { return h.parts.Load().action }

func (h *Hook) defined() bool { return h.parts.Load() != nil }

func (h *Hook) hears(stream, eventType string) bool {
	if !h.defined() {
		return false
	}
	on := h.Trigger().On
	return on != nil && on.Stream == stream && on.Matches(eventType)
}

type Trigger struct {
	On     *hooks.On
	Newest bool
	occurrence.Trigger
}

type Runner interface {
	Run(ctx context.Context, a *App, d dispatch.Due, note func(runstatus.Run))
	Missed(a *App, d dispatch.Due, late time.Duration)
}

func (h *Hook) LastRun() *runstatus.Run { return h.last.Load() }

func (h *Hook) run(ctx context.Context, a *App, d dispatch.Due, record func(run runstatus.Run)) {
	ctx, halt := context.WithCancelCause(ctx)
	defer halt(nil)
	h.mu.Lock()
	h.halt = halt
	h.mu.Unlock()
	h.action().Run(ctx, a, d, record)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.halt = nil
	if h.ended != nil {
		close(h.ended)
		h.ended = nil
	}
}

func (h *Hook) stop(cause error) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.halt != nil {
		h.halt(cause)
	}
	return h.halt != nil
}

func (h *Hook) ranSince(ctx context.Context, t time.Time) {
	h.until(ctx, func() bool {
		run := h.last.Load()
		return run != nil && !run.StartedAt.Before(t)
	})
}

func (h *Hook) idle(ctx context.Context) {
	h.until(ctx, func() bool { return h.halt == nil })
}

func (h *Hook) until(ctx context.Context, done func() bool) {
	for {
		h.mu.Lock()
		if done() {
			h.mu.Unlock()
			return
		}
		if h.ended == nil {
			h.ended = make(chan struct{})
		}
		ended := h.ended
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ended:
		}
	}
}

func (h *Hook) failed() bool {
	run := h.LastRun()
	return run != nil && run.Outcome == runstatus.OutcomeFailed
}

func failedRun(h *Hook, severity problem.Severity) []problem.Problem {
	if h.failed() {
		return []problem.Problem{{What: said.T("can't " + h.Name + ": " + h.LastRun().Reason), Severity: severity}}
	}
	return nil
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

func onStream(stream string) Trigger {
	return Trigger{On: &hooks.On{Stream: stream}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}
}

func onStreamAndEvery(stream string, d time.Duration) Trigger {
	t := onStream(stream)
	t.Schedule = occurrence.Schedule("@every " + d.String())
	return t
}

func every(name string, d time.Duration, action Runner) *Hook {
	return newHook(name, Trigger{Trigger: occurrence.Trigger{Schedule: occurrence.Schedule("@every " + d.String()), Staleness: d, Batch: true}}, action, false)
}

func hookKey(name string) string { return "hook:" + name }

func (g *graph) marks(h *Hook) clock.Marks {
	if m := h.marks.Load(); m != nil {
		return *m
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	m, err := atomicfile.Load[clock.Marks](g.saved, hookKey(h.Name))
	if err != nil {
		g.unreadable = append(g.unreadable, "entry for "+hookKey(h.Name)+" couldn't be read: "+err.Error())
	}
	h.marks.CompareAndSwap(nil, &m)
	return *h.marks.Load()
}
