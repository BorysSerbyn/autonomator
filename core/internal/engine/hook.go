package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type Hook interface {
	Name() string
	Triggers() []Trigger
	Act(ctx context.Context, d dispatch.Due) error
}

type Trigger struct {
	Stream string
	Event  string
	while  func() bool
	brings func() bool
}

const (
	theClock     = "the clock"
	stateChanges = "state changes"
)

func (t Trigger) inForce() bool { return t.while == nil || t.while() }

func (t Trigger) wakes() bool { return t.inForce() && (t.brings == nil || t.brings()) }

func (t Trigger) hears(stream, eventType string) bool {
	return t.Stream == stream && (automations.On{Stream: stream, Type: t.Event}).Matches(eventType)
}

func inForce(triggers []Trigger) bool { return slices.ContainsFunc(triggers, Trigger.inForce) }

func reachedBy(h Hook, stream string, evs []occurrence.Observed) (occurrence.Actual, bool) {
	var reaching []occurrence.Observed
	for _, t := range h.Triggers() {
		if t.Stream != stream {
			continue
		}
		for _, ev := range evs {
			if tick, ticked := occurrence.TickOf(ev); stream == theClock && ticked {
				if due, came := occurrence.Schedule(t.Event).Within(h.Name(), tick); came && t.wakes() {
					return due.Act(occurrence.OnEvent), true
				}
				continue
			}
			if ev.Reaches(h.Name()) && t.hears(stream, ev.Type) && t.wakes() {
				reaching = append(reaching, ev)
			}
		}
	}
	return occurrence.Of(h.Name(), occurrence.OnEvent, reaching...), len(reaching) > 0
}

type wake interface{ trigger() Trigger }

type (
	outsideWake Trigger
	stateWake   Trigger
)

func (w outsideWake) trigger() Trigger { return Trigger(w) }
func (w stateWake) trigger() Trigger   { return Trigger(w) }

func (w stateWake) onlyWhile(on func() bool) stateWake {
	w.while = on
	return w
}

func onStream(stream string) outsideWake { return outsideWake{Stream: stream} }

func every(d time.Duration) stateWake {
	return stateWake{Stream: theClock, Event: "@every " + d.String()}
}

func changeTo(n statustree.Node) stateWake { return stateWake{Stream: stateChanges, Event: n.Key()} }

var anAnswer = stateWake{Stream: stateChanges, Event: answers}

type keptRuns struct {
	hook string
	runs *archive.Archive[history.Entry]
}

func newRuns(hook string) keptRuns {
	return keptRuns{hook, archive.InMemory(archive.Keep[history.Entry]{Newest: 3})}
}

func (k *keptRuns) Name() string { return k.hook }

func (k *keptRuns) LastRun() *runstatus.Run {
	e, ok := k.runs.Newest(func(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) })
	if !ok {
		return nil
	}
	return &e.Run
}

func (k *keptRuns) file(e history.Entry) (history.Entry, error) {
	e.Hook = k.hook
	if open, ok := k.runs.Newest(func(o history.Entry) bool { return o.FinishedAt == nil && o.OccurrenceID == e.OccurrenceID }); ok && e.ID == "" && e.OccurrenceID != "" {
		e.ID = open.ID
	}
	if e.ID == "" {
		return k.runs.Append(e)
	}
	return e, k.runs.Change(e)
}

func (k *keptRuns) failed() bool {
	run := k.LastRun()
	return run != nil && run.Outcome == runstatus.OutcomeFailed
}

func (k *keptRuns) failure() *problem.Problem {
	if !k.failed() {
		return nil
	}
	return &problem.Problem{What: said.T("can't " + k.hook + ": " + k.LastRun().Reason), Severity: problem.Attention, Quiet: true, PassesPause: true}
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
