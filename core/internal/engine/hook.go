package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Hook struct {
	Name    string
	trigger func() Trigger
	act     Action
	runs    *archive.Archive[history.Entry]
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
	return &Hook{Name: name, trigger: func() Trigger { return t }, act: action, runs: archive.InMemory(componentRuns)}
}

func (h *Hook) Trigger() Trigger {
	if h.trigger == nil {
		return Trigger{}
	}
	return h.trigger()
}

func (h *Hook) action() Action { return h.act }

func (h *Hook) hears(stream, eventType string) bool { return h.Trigger().hears(stream, eventType) }

type Trigger struct {
	Stream string
	Event  string
}

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func (t Trigger) schedule() occurrence.Schedule {
	if t.Stream == theClock {
		return occurrence.Schedule(t.Event)
	}
	return ""
}

func (t Trigger) hears(stream, eventType string) bool {
	return t.Stream != theClock && t.Stream == stream && (automations.On{Stream: stream, Type: t.Event}).Matches(eventType)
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

type wakesSensor interface{ sensorTrigger() Trigger }

type wakesController interface{ controllerTrigger() Trigger }

type outside struct{ Trigger }

func onStream(stream string) outside { return outside{Trigger{Stream: stream}} }

func (o outside) sensorTrigger() Trigger { return o.Trigger }

type clockTick struct{ Trigger }

func every(d time.Duration) clockTick {
	return clockTick{Trigger{Stream: theClock, Event: "@every " + d.String()}}
}

func (c clockTick) sensorTrigger() Trigger     { return c.Trigger }
func (c clockTick) controllerTrigger() Trigger { return c.Trigger }

type stateChange struct{ Trigger }

func (s stateChange) controllerTrigger() Trigger { return s.Trigger }

func changeTo(n statustree.Node) stateChange {
	return stateChange{Trigger{Stream: stateChanges, Event: n.Key()}}
}

var anyChange = stateChange{Trigger{Stream: stateChanges}}
