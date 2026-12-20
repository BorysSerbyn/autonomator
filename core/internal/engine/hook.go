package engine

import (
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
}

type hookParts struct {
	trigger Trigger
	action  Action
	queued  bool
}

func newHook(name string, t Trigger, action Action, queued bool) *Hook {
	h := &Hook{Name: name}
	h.swap(t, action, queued)
	return h
}

func (h *Hook) swap(t Trigger, action Action, queued bool) {
	h.parts.Store(&hookParts{trigger: t, action: action, queued: queued})
}

func (h *Hook) Trigger() Trigger { return h.parts.Load().trigger }

func (h *Hook) Queued() bool { return h.parts.Load().queued }

func (h *Hook) action() Action { return h.parts.Load().action }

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

func (h *Hook) LastRun() *runstatus.Run { return h.last.Load() }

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

func every(d time.Duration) Trigger {
	return Trigger{Trigger: occurrence.Trigger{Schedule: occurrence.Schedule("@every " + d.String()), Staleness: d, Batch: true}}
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
