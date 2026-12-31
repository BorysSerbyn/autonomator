package todo

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func hour(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func ranFor(why occurrence.Actual, began time.Time, outcome runstatus.Outcome) *history.Entry {
	run := runstatus.Run{ID: "x/" + archive.Stamp(began), StartedAt: began, FinishedAt: new(began.Add(time.Minute)), Outcome: outcome, Origin: why.Stored(), Occurrence: why.Key()}
	if len(why.Observed()) == 0 {
		run.For = new(why.At())
	}
	return &history.Entry{Run: run, Events: why.Observed()}
}

func meeting(id string) occurrence.Observed {
	return occurrence.Observed{ID: id, Stream: "cal", Type: "started", At: t0, Data: map[string]any{"title": id}}
}

func settle(t *testing.T, l List, runs ...*history.Entry) {
	t.Helper()
	for _, e := range runs {
		for _, i := range l.All() {
			if err := l.Leaves(i.After(e)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func ok[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func add(t *testing.T, l List, items ...Item) {
	t.Helper()
	for _, i := range items {
		if err := l.Add(i); err != nil {
			t.Fatal(err)
		}
	}
}

func whatIsOn(l List) string {
	var out []string
	for _, i := range l.All() {
		var ids []string
		for _, ev := range i.Events {
			ids = append(ids, ev.ID)
		}
		what := strings.Join(ids, "+")
		if i.Time != nil {
			what = i.Time.Format("15")
		}
		out = append(out, what)
	}
	return strings.Join(out, ", ")
}

func TestARunSettlesEveryItemItWasForAndOnlyWhatItWasFor(t *testing.T) {
	one, two, three := meeting("1"), meeting("2"), meeting("3")
	both := occurrence.Of("x", occurrence.OnEvent, one, two)
	for what, c := range map[string]struct {
		has  []Item
		ran  *history.Entry
		want string
	}{
		"a batch, each an item": {[]Item{ForEvent(one, t0), ForEvent(two, t0)}, ranFor(both, hour(1), runstatus.OutcomeSuccess), ""},
		"part of a batch":       {[]Item{{Since: t0, WhatFor: history.WhatFor{Events: []occurrence.Observed{one, two, three}}}}, ranFor(both, hour(1), runstatus.OutcomeFailed), "3"},
		"a run of it that began before, as the clock was set back": {[]Item{ForEvent(one, t0)}, ranFor(both, hour(-1), runstatus.OutcomeSuccess), ""},
		"a run by hand of what waits":                              {[]Item{ForTime(hour(0), t0)}, ranFor(occurrence.At("x", occurrence.Manual, hour(0)), hour(1), runstatus.OutcomeSuccess), "09"},
		"another time's run":                                       {[]Item{ForTime(hour(0), t0)}, ranFor(occurrence.At("x", occurrence.OnEvent, hour(1)), hour(1), runstatus.OutcomeSuccess), "09"},
	} {
		l := ok(Open(t.TempDir()))(t)
		add(t, l, c.has...)
		settle(t, l, c.ran, c.ran)
		if got := whatIsOn(l); got != c.want {
			t.Errorf("%s: %q is left, want %q", what, got, c.want)
		}
	}
}

func TestNothingIsWrittenToAListThatIsntThere(t *testing.T) {
	why := errors.New("not there")
	l := Nowhere(why)
	if err := l.Add(ForTime(hour(1), hour(1))); !errors.Is(err, why) {
		t.Errorf("adding: %v", err)
	}
	if !l.Empty() || len(l.All()) != 0 {
		t.Error("it doesn't read as empty")
	}
}
