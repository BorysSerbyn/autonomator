package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Hook struct {
	Name    string
	Trigger Trigger
	Action  Runner
	Queued  bool
	last    atomic.Pointer[runstatus.Run]
	mu      sync.Mutex
	ended   chan struct{}
}

type Trigger struct {
	On *hooks.On
	occurrence.Trigger
}

type Runner interface {
	Run(ctx context.Context, d dispatch.Due) error
	Missed(d dispatch.Due, late time.Duration)
}

func (h *Hook) LastRun() *runstatus.Run { return h.last.Load() }

func (h *Hook) run(ctx context.Context, d dispatch.Due) {
	started := time.Now()
	err := h.Action.Run(ctx, d)
	ended := time.Now()
	run := runstatus.Run{StartedAt: started, FinishedAt: &ended, Outcome: runstatus.OutcomeSuccess}
	if err != nil {
		run.Outcome, run.Reason = runstatus.OutcomeFailed, err.Error()
	}
	h.last.Store(&run)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended != nil {
		close(h.ended)
		h.ended = nil
	}
}

func (h *Hook) ranSince(ctx context.Context, t time.Time) {
	for {
		h.mu.Lock()
		if run := h.last.Load(); run != nil && !run.StartedAt.Before(t) {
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
