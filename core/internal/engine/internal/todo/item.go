package todo

import (
	"cmp"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Item struct {
	id         string
	Since      time.Time `json:"since"`
	PassedOver bool      `json:"passedOver,omitempty"`
	history.WhatFor
}

func ForEvent(ev occurrence.Observed, since time.Time) Item {
	return Item{Since: since, WhatFor: history.WhatFor{Events: []occurrence.Observed{ev}}}
}

func ForTime(at, since time.Time) Item {
	return Item{Since: since, WhatFor: history.WhatFor{Time: &at}}
}

func (i Item) ID() string { return i.id }

func (i Item) Filed() (string, time.Time) { return i.id, i.Since }

func (i Item) FiledAs(id string) Item { i.id = id; return i }

func (i Item) For(hook string) occurrence.Actual {
	if i.Time != nil {
		return occurrence.At(hook, occurrence.OnEvent, i.Time.Local())
	}
	var evs []occurrence.Observed
	for _, ev := range i.Events {
		ev.Heard = cmp.Or(ev.Heard, i.Since)
		evs = append(evs, ev)
	}
	return occurrence.Of(hook, occurrence.OnEvent, evs...)
}

func (i Item) DueSince() time.Time {
	since := i.Since
	if i.Time != nil {
		since = occurrence.Earlier(since, *i.Time)
	}
	for _, ev := range i.Events {
		since = occurrence.Earlier(since, ev.At)
	}
	return since
}

func (i Item) After(e *history.Entry) (left Item) {
	if e.IsDue() {
		_, i.WhatFor = i.RanIn(e)
	}
	return i
}
