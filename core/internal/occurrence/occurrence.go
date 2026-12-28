package occurrence

import (
	"slices"
	"time"
)

const (
	OnEvent  = "event"
	Manual   = "manual"
	CatchUp  = "catch-up"
	Backfill = "backfill"
)

const StoredClock = "schedule"

const MaxBatch = 100

func CatchesUp(origin string) bool { return origin == CatchUp || origin == Backfill }

type facts struct {
	hook   string
	origin string
	events []Event
}

type Actual struct{ facts }

type Expected struct{ facts }

func At(hook, origin string, t time.Time) Actual {
	return Actual{facts{hook: hook, origin: origin, events: []Event{Synthetic{At: t}}}}
}

func Of(hook, origin string, evs ...Observed) Actual {
	events := make([]Event, 0, len(evs))
	for _, e := range evs {
		events = append(events, e)
	}
	return Actual{facts{hook: hook, origin: origin}.holding(events)}
}

func (o facts) holding(events []Event) facts {
	o.events = events
	return o
}

func (o facts) last() Event {
	if len(o.events) == 0 {
		return Synthetic{}
	}
	return o.events[len(o.events)-1]
}

func (o facts) Hook() string { return o.hook }

func (o facts) Origin() string { return o.origin }

func (o facts) Stored() string { return o.last().stored(o.origin) }

func (o facts) Empty() bool { return len(o.events) == 0 }

func (o facts) Len() int { return len(o.events) }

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

func (o facts) ID() string { return o.Stored() + ":" + o.last().id() }

func (o facts) ForText() string { return o.last().forText(o.ID()) }

func (o facts) MissedText(late time.Duration) (log, reason string) {
	return o.last().missedText(o.ID(), late)
}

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

func (o facts) CatchesUp() bool { return CatchesUp(o.origin) }

func (o facts) Stale(now time.Time, staleness time.Duration) (late time.Duration, stale bool) {
	late = now.Sub(o.At())
	return late, late > staleness
}

func (o facts) Input() map[string]any {
	return map[string]any{"kind": o.Stored(), "id": o.ID(), "at": o.At().Format(time.RFC3339)}
}

func (a Actual) With(next Actual) Actual {
	origin := a.origin
	if next.origin == Manual {
		origin = Manual
	}
	events := append(a.Observed(), next.Observed()...)
	switch {
	case len(events) > 0:
		return Of(a.hook, origin, events...)
	case a.origin == Manual:
		return a
	}
	return next
}

func (a Actual) IsATime() bool {
	_, is := a.last().(Synthetic)
	return is && len(a.events) > 0 && a.origin == OnEvent
}

func (a Actual) Covers(o Actual) bool {
	return len(o.events) > 0 && a.origin == o.origin && !slices.ContainsFunc(o.events, func(e Event) bool {
		return !slices.ContainsFunc(a.events, func(is Event) bool { return is.key() == e.key() })
	})
}

func (a Actual) Newest(n int) (newest, rest Actual) {
	from := max(0, len(a.events)-n)
	return Actual{a.holding(a.events[from:])}, Actual{a.holding(a.events[:from])}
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

func (e Expected) Act(origin string) Actual {
	o := e.facts
	o.origin = origin
	return Actual{o}
}

func Later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func Earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
