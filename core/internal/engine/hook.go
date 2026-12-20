package engine

import (
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Hook struct {
	Name  string
	parts atomic.Pointer[hookParts]
	runs  *archive.Archive[history.Entry]
}

type hookParts struct {
	trigger Trigger
	action  Action
}

const rateWindow = time.Hour

var componentRuns = archive.Keep[history.Entry]{Newest: 3}

var automationRuns = archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, As: func(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted}
	if r := e.Result; r != nil {
		kept.Result = &llm.Result{Backend: r.Backend, CostUSD: r.CostUSD}
	}
	return kept
}}

func newHook(name string, t Trigger, action Action) *Hook {
	h := &Hook{Name: name, runs: archive.InMemory(componentRuns)}
	h.swap(t, action)
	return h
}

func (h *Hook) swap(t Trigger, action Action) {
	h.parts.Store(&hookParts{trigger: t, action: action})
}

func (h *Hook) Trigger() Trigger { return h.parts.Load().trigger }

func (h *Hook) action() Action { return h.parts.Load().action }

func (h *Hook) defined() bool { return h.parts.Load() != nil }

func (h *Hook) hears(stream, eventType string) bool {
	if !h.defined() {
		return false
	}
	return h.Trigger().hears(stream, eventType)
}

type Trigger struct {
	Stream string
	Event  string
}

const theClock = "the clock"

func (t Trigger) schedule() occurrence.Schedule {
	if t.Stream == theClock {
		return occurrence.Schedule(t.Event)
	}
	return ""
}

func (t Trigger) hears(stream, eventType string) bool {
	return t.Stream != theClock && t.Stream == stream && (hooks.On{Stream: stream, Type: t.Event}).Matches(eventType)
}

func (t Trigger) occurrences(d Delivery) occurrence.Trigger {
	return occurrence.Trigger{Schedule: t.schedule(), Staleness: d.Staleness, Rate: d.Rate, Batch: d.Batch, Expect: d.Expect}
}

type Delivery struct {
	Staleness time.Duration
	Rate      int
	Batch     bool
	Newest    bool
	Expect    occurrence.Expectation
}

type delivering interface {
	delivery() Delivery
}

func (h *Hook) LastRun() *runstatus.Run {
	e, ok := h.runs.Newest(func(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) })
	if !ok {
		return nil
	}
	return &e.Run
}

func (h *Hook) file(e history.Entry) (history.Entry, error) {
	e.Hook = h.Name
	if open, ok := h.runs.Newest(func(o history.Entry) bool { return o.FinishedAt == nil && o.OccurrenceID == e.OccurrenceID }); ok && e.ID == "" && e.OccurrenceID != "" {
		e.ID = open.ID
	}
	if e.ID == "" {
		return h.runs.Append(e)
	}
	return e, h.runs.Change(e)
}

func (h *Hook) failed() bool {
	run := h.LastRun()
	return run != nil && run.Outcome == runstatus.OutcomeFailed
}

func failedRun(h *Hook, doing string, severity problem.Severity) []problem.Problem {
	if h.failed() {
		return []problem.Problem{{What: said.T("can't " + doing + ": " + h.LastRun().Reason), Severity: severity}}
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

func onStream(stream string) Trigger { return Trigger{Stream: stream} }

func every(d time.Duration) Trigger { return Trigger{Stream: theClock, Event: "@every " + d.String()} }
