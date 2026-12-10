package occurrence

import (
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

type facts struct {
	hook    string
	trigger string
	events  []Event
}

type Actual struct{ facts }

type Expected struct{ facts }

func At(hook, trigger string, t time.Time) Actual {
	return Actual{facts{hook: hook, trigger: trigger, events: []Event{Synthetic{At: t}}}}
}

func Of(hook, trigger string, evs ...Observed) Actual {
	events := make([]Event, 0, len(evs))
	for _, e := range evs {
		events = append(events, e)
	}
	return Actual{facts{hook: hook, trigger: trigger}.holding(events)}
}

func (o facts) holding(events []Event) facts {
	o.events = events[max(0, len(events)-MaxBatch):]
	return o
}

func (o facts) last() Event {
	if len(o.events) == 0 {
		return Synthetic{}
	}
	return o.events[len(o.events)-1]
}

func (o facts) Hook() string { return o.hook }

func (o facts) Trigger() string { return o.trigger }

func (o facts) Empty() bool { return len(o.events) == 0 }

func (o facts) Len() int { return len(o.events) }

func (o facts) Clocked() bool {
	_, ok := o.last().(Synthetic)
	return ok && !o.Empty()
}

func (o facts) At() time.Time {
	var at time.Time
	for _, e := range o.events {
		if e.at().After(at) {
			at = e.at()
		}
	}
	return at
}

func (o facts) Earliest() time.Time {
	var at time.Time
	for _, e := range o.events {
		if at.IsZero() || e.at().Before(at) {
			at = e.at()
		}
	}
	return at
}

func (o facts) ID() string { return o.trigger + ":" + o.last().id() }

func (o facts) Key() string { return o.last().key() }

func (o facts) Observed() []Observed {
	var out []Observed
	for _, e := range o.events {
		if ob, ok := e.(Observed); ok {
			out = append(out, ob)
		}
	}
	return out
}

func (o facts) CatchesUp() bool { return CatchesUp(o.trigger) }

func (o facts) Stale(now time.Time, staleness time.Duration) (late time.Duration, stale bool) {
	late = now.Sub(o.At())
	return late, late > staleness
}

func (o facts) Input() map[string]any {
	return map[string]any{"kind": o.trigger, "id": o.ID(), "at": o.At().Format(time.RFC3339)}
}

func (a Actual) With(next Actual) Actual {
	if a.Clocked() || next.Clocked() {
		return next
	}
	return Of(a.hook, a.trigger, append(a.Observed(), next.Observed()...)...)
}

func (a Actual) Split(now time.Time, staleness time.Duration) (fresh, stale Actual) {
	fresh, stale = Actual{a.holding(nil)}, Actual{a.holding(nil)}
	for _, e := range a.events {
		if now.Sub(e.at()) > staleness {
			stale.events = append(stale.events, e)
		} else {
			fresh.events = append(fresh.events, e)
		}
	}
	return fresh, stale
}

func (e Expected) Act(trigger string) Actual {
	o := e.facts
	o.trigger = trigger
	return Actual{o}
}
