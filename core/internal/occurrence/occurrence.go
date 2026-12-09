package occurrence

import (
	"slices"
	"time"
)

const (
	Scheduled = "schedule"
	Manual    = "manual"
	Backfill  = "backfill"
	CatchUp   = "catch-up"
	OnEvent   = "event"
)

const MaxBatch = 100

func CatchesUp(trigger string) bool { return trigger == CatchUp || trigger == Backfill }

type Occurrence struct {
	Hook    string
	Trigger string
	Events  []Event
}

type Actual struct{ Occurrence }

type Expected struct{ Occurrence }

func At(hook, trigger string, t time.Time) Actual {
	return Actual{Occurrence{Hook: hook, Trigger: trigger, Events: []Event{Synthetic{At: t}}}}
}

func Of(hook, trigger string, evs ...Observed) Actual {
	events := make([]Event, 0, len(evs))
	for _, e := range evs {
		events = append(events, e)
	}
	return Actual{Occurrence{Hook: hook, Trigger: trigger}.holding(events)}
}

func (o Occurrence) holding(events []Event) Occurrence {
	o.Events = events[max(0, len(events)-MaxBatch):]
	return o
}

func (o Occurrence) last() Event {
	if len(o.Events) == 0 {
		return Synthetic{}
	}
	return o.Events[len(o.Events)-1]
}

func (o Occurrence) At() time.Time {
	var at time.Time
	for _, e := range o.Events {
		if e.at().After(at) {
			at = e.at()
		}
	}
	return at
}

func (o Occurrence) ID() string { return o.Trigger + ":" + o.last().id() }

func (o Occurrence) Key() string { return o.last().key() }

func (o Occurrence) Observed() []Observed {
	var out []Observed
	for _, e := range o.Events {
		if ob, ok := e.(Observed); ok {
			out = append(out, ob)
		}
	}
	return out
}

func (o Occurrence) CatchesUp() bool { return CatchesUp(o.Trigger) }

func (o Occurrence) Stale(now time.Time, staleness time.Duration) (late time.Duration, stale bool) {
	late = now.Sub(o.At())
	return late, late > staleness
}

func (o Occurrence) Input() map[string]any {
	return map[string]any{"kind": o.Trigger, "id": o.ID(), "at": o.At().Format(time.RFC3339)}
}

func (a Actual) With(next Actual) Actual {
	return Actual{a.holding(append(slices.Clone(a.Events), next.Events...))}
}

func (a Actual) Split(now time.Time, staleness time.Duration) (fresh, stale Actual) {
	fresh, stale = Actual{a.holding(nil)}, Actual{a.holding(nil)}
	for _, e := range a.Events {
		if now.Sub(e.at()) > staleness {
			stale.Events = append(stale.Events, e)
		} else {
			fresh.Events = append(fresh.Events, e)
		}
	}
	return fresh, stale
}

func (e Expected) Act(trigger string) Actual {
	o := e.Occurrence
	o.Trigger = trigger
	return Actual{o}
}
