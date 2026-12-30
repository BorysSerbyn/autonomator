package todo

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Item struct {
	id    string
	Since time.Time `json:"since"`
	history.WhatFor
	Gap *Gap `json:"gap,omitempty"`
}

type Gap struct {
	Origin     string            `json:"origin"`
	Outcome    runstatus.Outcome `json:"outcome,omitempty"`
	Reason     string            `json:"reason,omitempty"`
	ReasonSays said.Text         `json:"reasonSays,omitzero"`
	Run        string            `json:"run,omitempty"`
	Closed     *time.Time        `json:"closed,omitempty"`
	Dismissed  bool              `json:"dismissed,omitempty"`
	CatchUp    *CatchUp          `json:"catchUp,omitempty"`
}

type CatchUp struct {
	StartedAt time.Time `json:"startedAt"`
	Ran       bool      `json:"ran,omitempty"`
}

func ForEvent(ev occurrence.Observed, since time.Time) Item {
	return Item{Since: since, WhatFor: history.WhatFor{Events: []occurrence.Observed{ev}}}
}

func ForTime(at, since time.Time) Item {
	return Item{Since: since, WhatFor: history.WhatFor{Time: &at}}
}

func Missed(at, since time.Time, origin string) Item {
	i := ForTime(at, since)
	i.Gap = &Gap{Origin: origin, Outcome: runstatus.OutcomeMissed, Reason: "not run"}
	if origin == occurrence.Backfill {
		i.Gap.Outcome, i.Gap.Reason = "", "not run yet"
	}
	return i
}

func (i Item) ID() string { return i.id }

func (i Item) Filed() (string, time.Time) {
	if i.Gap != nil {
		return i.id, i.For("").At()
	}
	return i.id, i.Since
}

func (i Item) FiledAs(id string) Item { i.id = id; return i }

func (i Item) origin() string {
	switch {
	case i.Gap == nil:
		return occurrence.OnEvent
	case i.Gap.Origin == occurrence.Backfill:
		return occurrence.Backfill
	}
	return occurrence.CatchUp
}

func (i Item) For(hook string) occurrence.Actual {
	if i.Time != nil {
		return occurrence.At(hook, i.origin(), i.Time.Local())
	}
	return occurrence.Of(hook, i.origin(), i.Events...)
}

func (i Item) open() bool { return i.Gap != nil && i.Gap.Closed == nil }

func (i Item) Waits() bool { return i.Gap == nil }

func (i Item) CatchesUp() bool { return i.open() && i.Gap.CatchUp != nil && !i.Gap.CatchUp.Ran }

func (i Item) Due() bool { return i.Waits() || i.CatchesUp() }

func (i Item) DueSince() time.Time {
	if i.CatchesUp() {
		return i.Gap.CatchUp.StartedAt
	}
	since := i.Since
	if i.Time != nil {
		since = occurrence.Earlier(since, *i.Time)
	}
	for _, ev := range i.Events {
		since = occurrence.Earlier(since, ev.At)
	}
	return since
}

func (i Item) Without(others []Item) Item {
	if i.Time != nil && slices.ContainsFunc(others, func(o Item) bool { return i.HasAnyOf(o.WhatFor) }) {
		i.Time = nil
	}
	i.Events = slices.DeleteFunc(slices.Clone(i.Events), func(ev occurrence.Observed) bool {
		return slices.ContainsFunc(others, func(o Item) bool { return o.Has(ev) })
	})
	return i
}

func (i Item) RanIn(e *history.Entry) (ran, left Item) {
	ran, left = i, i
	ran.WhatFor = history.WhatFor{}
	if i.Waits() && (e.Origin != occurrence.OnEvent && e.Origin != occurrence.StoredClock || e.StartedAt.Before(i.DueSince())) || !i.Waits() && !i.open() {
		return ran, left
	}
	if i.Waits() || i.isCaughtUpBy(e) || filedAt(i.Gap.Run).Before(filedAt(e.ID)) {
		ran.WhatFor, left.WhatFor = i.WhatFor.RanIn(e)
	}
	return ran, left
}

func (i Item) isCaughtUpBy(e *history.Entry) bool {
	return i.CatchesUp() && occurrence.CatchesUp(e.Origin) && !e.StartedAt.Before(i.Gap.CatchUp.StartedAt)
}

func filedAt(run string) time.Time {
	_, id, _ := strings.Cut(run, "/")
	at, _ := archive.Stamped(id)
	return at
}

func (i Item) after(e *history.Entry, counts bool) (is Item, stays bool) {
	worked := e.Outcome == runstatus.OutcomeSuccess
	gap := Gap{Origin: e.Origin}
	switch {
	case i.Waits() && (worked || !counts):
		return i, false
	case !i.Waits():
		gap = *i.Gap
	}
	if i.isCaughtUpBy(e) {
		gap.CatchUp = &CatchUp{StartedAt: gap.CatchUp.StartedAt, Ran: true}
	}
	if gap.Run = e.ID; worked {
		gap.Closed = cmp.Or(e.FinishedAt, &e.StartedAt)
	} else {
		gap = gap.after(e.Run)
	}
	i.Gap, i.Events = &gap, slices.Clone(i.Events)
	for at, ev := range i.Events {
		if e.ID != "" && slices.ContainsFunc(e.Events, ev.Is) {
			i.Events[at] = theName(ev)
		}
	}
	return i, !worked || gap.CatchUp != nil
}

func theName(ev occurrence.Observed) occurrence.Observed {
	return occurrence.Observed{ID: ev.ID, Stream: ev.Stream, At: ev.At}
}

func Named(events []occurrence.Observed) (names []occurrence.Observed) {
	for _, ev := range events {
		names = append(names, theName(ev))
	}
	return names
}

func (g Gap) after(run runstatus.Run) Gap {
	g.Run, g.Outcome, g.Reason, g.ReasonSays = run.ID, run.Outcome, run.Reason, run.ReasonSays
	return g
}

func (i Item) Failed(run runstatus.Run) Item {
	gap := i.Gap.after(run)
	i.Gap = &gap
	return i
}

var errNotKept = errors.New("its event wasn't kept")

func (i Item) Recall(hook string, record func(run string) (*history.Entry, error)) (occurrence.Actual, error) {
	if len(i.Events) == 0 || i.Gap.Run == "" {
		return i.For(hook), nil
	}
	e, err := record(i.Gap.Run)
	if err != nil {
		return i.For(hook), err
	}
	of := i.For(hook)
	i.Events = slices.Clone(i.Events)
	for at, ev := range i.Events {
		if kept := slices.IndexFunc(e.Events, ev.Is); kept >= 0 {
			i.Events[at] = e.Events[kept]
		}
	}
	i.Events = slices.DeleteFunc(i.Events, func(ev occurrence.Observed) bool { return ev.Type == "" })
	if i.IsOver() {
		return of, fmt.Errorf("%s: %w", of.Key(), errNotKept)
	}
	return i.For(hook), nil
}

func (i Item) Shown() runstatus.Gap {
	of, g := i.For(""), i.Gap
	return runstatus.Gap{Occurrence: of.Key(), At: of.At(), Origin: g.Origin, Outcome: g.Outcome, Reason: g.Reason, ReasonSays: g.ReasonSays, Run: g.Run, Health: g.Outcome.Health()}
}
