package history

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type WhatFor struct {
	Time   *time.Time            `json:"time,omitempty"`
	Events []occurrence.Observed `json:"events,omitempty"`
}

func (e *Entry) WhatFor() (w WhatFor, some bool) {
	if at, err := time.Parse(time.RFC3339, e.Occurrence); err == nil && e.Origin == occurrence.StoredClock {
		return WhatFor{Time: &at}, true
	}
	if e.Origin == occurrence.OnEvent && len(e.Events) == 0 {
		return WhatFor{Events: NamedAs(e.Occurrence, *cmp.Or(e.For, &e.StartedAt))}, true
	}
	return WhatFor{Events: e.Events}, len(e.Events) > 0
}

func NamedAs(key string, at time.Time) []occurrence.Observed {
	stream, id, _ := strings.Cut(key, ":")
	return []occurrence.Observed{{Stream: stream, ID: id, At: at}}
}

func (e *Entry) Names(ev occurrence.Observed) bool {
	return slices.ContainsFunc(e.Events, ev.Is) || slices.ContainsFunc(e.EventsNamed, func(name string) bool { return name == ev.Key() })
}

func (e *Entry) IsFor(ev occurrence.Observed) bool {
	_, left := WhatFor{Events: []occurrence.Observed{ev}}.RanIn(e)
	return e.Origin == occurrence.OnEvent && left.IsOver()
}

func (e *Entry) namesAll() bool { return len(e.Events) > 0 && e.EventsNotKept == len(e.EventsNamed) }

func (w WhatFor) IsOver() bool { return w.Time == nil && len(w.Events) == 0 }

func (w WhatFor) Key() string {
	switch n := len(w.Events); {
	case w.Time != nil:
		return occurrence.Key(*w.Time)
	case n > 0:
		return w.Events[n-1].Key()
	}
	return occurrence.Key(time.Time{})
}

func (w WhatFor) Has(ev occurrence.Observed) bool { return slices.ContainsFunc(w.Events, ev.Is) }

func (w WhatFor) HasAnyOf(o WhatFor) bool {
	return w.Time != nil && o.Time != nil && w.Time.Unix() == o.Time.Unix() || slices.ContainsFunc(o.Events, w.Has)
}

func (w WhatFor) RanIn(e *Entry) (ran, left WhatFor) {
	if w.wasWholeIn(e) {
		return w, WhatFor{}
	}
	if !slices.ContainsFunc(w.Events, e.Names) {
		return WhatFor{}, w
	}
	for _, ev := range w.Events {
		if e.Names(ev) {
			ran.Events = append(ran.Events, ev)
		} else {
			left.Events = append(left.Events, ev)
		}
	}
	return ran, left
}

func (w WhatFor) wasWholeIn(e *Entry) bool {
	mayBe := !e.namesAll() || occurrence.CatchesUp(e.Origin)
	return mayBe && (w.Time == nil || e.Origin != occurrence.Manual) && e.Occurrence == w.Key()
}
