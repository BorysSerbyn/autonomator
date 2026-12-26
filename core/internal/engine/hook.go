package engine

import (
	"cmp"
	"context"
	"fmt"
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
	flow    *Flow
	trigger func() Trigger
	needed  func() bool
	act     Action
	task    func() task
	pace    pace
	runs    *archive.Archive[history.Entry]
}

type task struct {
	request string
	do      func(ctx context.Context) error
}

type pace struct {
	atMostEvery time.Duration
	retryAfter  time.Duration
}

const rateWindow = time.Hour

var ownHookRuns = archive.Keep[history.Entry]{Newest: 3}

var automationRuns = archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, As: func(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted}
	if r := e.Result; r != nil {
		kept.Result = &llm.Result{Backend: r.Backend, CostUSD: r.CostUSD}
	}
	return kept
}}

func newHook(name string, hears wake, f Flow, action Action) *Hook {
	hears.readBy(name, f)
	return &Hook{Name: name, flow: &f, trigger: hears.now, act: action, runs: archive.InMemory(ownHookRuns)}
}

func (h *Hook) theAppsOwn() bool { return h.flow != nil }

func (h *Hook) Trigger() Trigger {
	if h.trigger == nil {
		return Trigger{}
	}
	return h.trigger()
}

func (h *Hook) inForce() bool { return h.Trigger() != Trigger{} }

func (h *Hook) hasToRun() bool { return h.needed == nil || h.needed() || h.failed() }

func (h *Hook) action() Action { return h.act }

func (h *Hook) hears(stream, eventType string) bool { return h.Trigger().hears(stream, eventType) }

func (h *Hook) reachedBy(stream string, evs []occurrence.Observed) (occurrence.Actual, bool) {
	t := h.Trigger()
	if t.Stream != stream {
		return occurrence.Actual{}, false
	}
	var reaching []occurrence.Observed
	for _, ev := range evs {
		if tick, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
			if due, came := occurrence.Schedule(t.Event).Within(h.Name, tick); came {
				return due.Act(occurrence.OnEvent), true
			}
			continue
		}
		if ev.Reaches(h.Name) && t.hears(stream, ev.Type) {
			reaching = append(reaching, ev)
		}
	}
	return occurrence.Of(h.Name, occurrence.OnEvent, reaching...), len(reaching) > 0
}

type Trigger struct {
	Stream string
	Event  string
}

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func (t Trigger) hears(stream, eventType string) bool {
	return t.Stream == stream && (automations.On{Stream: stream, Type: t.Event}).Matches(eventType)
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

func (h *Hook) failure() *problem.Problem {
	if !h.failed() {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + h.Name + ": " + h.LastRun().Reason)}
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

type wake struct {
	Trigger
	by    runstatus.Waker
	reads In
	while func() bool
	whose func() string
}

func (w wake) onlyWhile(on func() bool) wake {
	w.while = on
	return w
}

func onStream(stream string) wake {
	return wake{Trigger: Trigger{Stream: stream}, by: runstatus.Waker{Stream: stream}, reads: In{Outside: true}}
}

func every(d time.Duration) wake {
	schedule := "@every " + d.String()
	return wake{Trigger: Trigger{Stream: theClock, Event: schedule}, by: runstatus.Waker{Schedule: schedule}, reads: In{State: true}}
}

func changeTo(n statustree.Node) wake {
	return wake{Trigger: Trigger{Stream: stateChanges, Event: n.Key()}, by: runstatus.Waker{Thing: n.Key()}, reads: In{State: true}}
}

func changeToIts(key func() string) wake {
	return wake{Trigger: Trigger{Stream: stateChanges}, reads: In{State: true}, whose: key}
}

var anAnswer = wake{Trigger: Trigger{Stream: stateChanges, Event: answers}, reads: In{State: true}}

func (w wake) now() Trigger {
	if w.while != nil && !w.while() {
		return Trigger{}
	}
	if w.whose != nil {
		key := w.whose()
		if key == "" {
			return Trigger{}
		}
		return Trigger{Stream: w.Stream, Event: key}
	}
	return w.Trigger
}

func (w wake) wokenBy() runstatus.Waker {
	if w.whose != nil {
		return runstatus.Waker{Thing: w.whose()}
	}
	return w.by
}

func (w wake) readBy(name string, f Flow) {
	if w.reads.Outside && !f.In.Outside || w.reads.State && !f.In.State || w.reads.Status && !f.In.Status {
		panic(fmt.Sprintf("%s is woken by %s, which its kind doesn't read", name, cmp.Or(w.Stream, "nothing")))
	}
}
