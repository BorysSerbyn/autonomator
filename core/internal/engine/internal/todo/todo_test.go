package todo

import (
	"errors"
	"fmt"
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
		for _, i := range l.Unsettled() {
			if ran, _ := i.RanIn(e); e.Ended() && !ran.IsOver() {
				if _, err := l.Ran(i, e, true); err != nil {
					t.Fatal(err)
				}
			}
		}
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
	for _, i := range l.Unsettled() {
		var ids []string
		for _, ev := range i.Events {
			ids = append(ids, ev.ID)
		}
		what := strings.Join(ids, "+")
		if i.Time != nil {
			what = i.Time.Format("15")
		}
		if i.Gap != nil {
			what += fmt.Sprintf(" is a gap (%s)", i.Gap.Outcome)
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
		ran  []*history.Entry
		want string
	}{
		"a batch that works, one of it a gap already": {[]Item{ForEvent(one, t0), ForEvent(two, t0)}, []*history.Entry{ranFor(occurrence.Of("x", occurrence.OnEvent, one), hour(1), runstatus.OutcomeFailed), ranFor(both, hour(2), runstatus.OutcomeSuccess)}, ""},
		"a batch that fails, each an item":            {[]Item{ForEvent(one, t0), ForEvent(two, t0)}, []*history.Entry{ranFor(both, hour(1), runstatus.OutcomeFailed)}, "1 is a gap (failed), 2 is a gap (failed)"},
		"part of a batch":                             {[]Item{{Since: t0, WhatFor: history.WhatFor{Events: []occurrence.Observed{one, two, three}}}}, []*history.Entry{ranFor(both, hour(1), runstatus.OutcomeFailed)}, "3, 1+2 is a gap (failed)"},
		"a run before it was heard of":                {[]Item{ForEvent(one, t0)}, []*history.Entry{ranFor(both, hour(-1), runstatus.OutcomeSuccess)}, "1"},
		"a run by hand of what waits":                 {[]Item{ForTime(hour(0), t0)}, []*history.Entry{ranFor(occurrence.At("x", occurrence.Manual, hour(0)), hour(1), runstatus.OutcomeSuccess)}, "09"},
		"an older run of a gap":                       {[]Item{ForTime(hour(0), t0)}, []*history.Entry{ranFor(occurrence.At("x", occurrence.OnEvent, hour(0)), hour(2), runstatus.OutcomeFailed), ranFor(occurrence.At("x", occurrence.OnEvent, hour(0)), hour(1), runstatus.OutcomeSuccess)}, "09 is a gap (failed)"},
	} {
		l := InMemory()
		add(t, l, c.has...)
		settle(t, l, append(c.ran, c.ran...)...)
		if got := whatIsOn(l); got != c.want {
			t.Errorf("%s: %q is left, want %q", what, got, c.want)
		}
	}
}

func TestABatchCutOffHalfwayIntoItsGapLosesNoneOfItsEventsWhenItFailsAgain(t *testing.T) {
	one, two := meeting("1"), meeting("2")
	gap := ForEvent(one, t0)
	gap.Gap = &Gap{Origin: occurrence.OnEvent, Outcome: runstatus.OutcomeFailed, Run: "x/" + archive.Stamp(hour(1))}
	l := InMemory()
	for _, i := range []Item{gap, {Since: t0, WhatFor: history.WhatFor{Events: []occurrence.Observed{one, two}}}} {
		if err := l.Adopt(i); err != nil {
			t.Fatal(err)
		}
	}
	settle(t, l, ranFor(occurrence.Of("x", occurrence.OnEvent, one, two), hour(2), runstatus.OutcomeFailed))
	if got := whatIsOn(l); got != "1 is a gap (failed), 2 is a gap (failed)" {
		t.Fatalf("left: %q", got)
	}
}

func TestACatchUpHasTheEventsItsGapNames(t *testing.T) {
	l := InMemory()
	add(t, l, Item{Since: t0, WhatFor: history.WhatFor{Events: []occurrence.Observed{meeting("1"), meeting("2")}}})
	failed := ranFor(occurrence.Of("x", occurrence.OnEvent, meeting("1"), meeting("2")), hour(1), runstatus.OutcomeFailed)
	settle(t, l, failed)
	if err := l.CatchUp([]string{failed.Occurrence}, hour(2)); err != nil {
		t.Fatal(err)
	}
	gap := l.Due()[0]
	if gap.Events[0].Data != nil {
		t.Fatalf("the gap has what its run's record has: %+v", gap.Events)
	}
	for what, c := range map[string]struct {
		kept []occurrence.Observed
		want int
	}{"all": {failed.Events, 2}, "only the newest": {failed.Events[1:], 1}, "none": {nil, 0}} {
		why, err := gap.Recall("x", func(string) (*history.Entry, error) { return &history.Entry{Events: c.kept}, nil })
		if (err == nil) != (c.want > 0) || err == nil && (why.Len() != c.want || why.Observed()[0].Data == nil) {
			t.Errorf("with %s of it kept: %+v %v", what, why, err)
		}
	}
	settle(t, l, ranFor(occurrence.Of("x", occurrence.CatchUp, meeting("2")), hour(3), runstatus.OutcomeSuccess))
	if c := l.CatchingUp(); c == nil || c.Done != 1 || c.Left != 0 || len(l.Due()) != 0 {
		t.Fatalf("once it ran for what's left of it: %+v", c)
	}
}

func TestOnlySoManyGapsAreOpen(t *testing.T) {
	l := InMemory()
	for i := range runstatus.MaxGaps + 2 {
		add(t, l, Missed(t0.Add(time.Duration(i)*time.Minute), t0, occurrence.StoredClock))
	}
	if open := l.Gaps(); len(open) != runstatus.MaxGaps || !open[0].At.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("%d open, the oldest %v", len(open), open[0].At)
	}
}

func TestACatchUpsProgressIsOnTheGapsItTook(t *testing.T) {
	l := InMemory()
	for h := range 3 {
		add(t, l, Missed(hour(h), t0, occurrence.StoredClock))
	}
	if err := l.CatchUp([]string{occurrence.Key(hour(0)), occurrence.Key(hour(1))}, hour(5)); err != nil {
		t.Fatal(err)
	}
	if c := l.CatchingUp(); c == nil || c.Left != 2 || !c.StartedAt.Equal(hour(5)) || len(l.Due()) != 2 {
		t.Fatalf("taken: %+v", c)
	}
	settle(t, l, ranFor(occurrence.At("x", occurrence.CatchUp, hour(0)), hour(5), runstatus.OutcomeSuccess), ranFor(occurrence.At("x", occurrence.CatchUp, hour(1)), hour(6), runstatus.OutcomeFailed))
	if c := l.CatchingUp(); c.Done != 1 || c.Failed != 1 || c.Left != 0 || len(l.Due()) != 0 {
		t.Fatalf("ran: %+v", c)
	}
	if stale, err := l.Stale(hour(10)); err != nil || len(stale) != 1 {
		t.Fatalf("only the gap it didn't take ages out while it catches up: %v %v", stale, err)
	}
	if err := l.EndCatchUp(); err != nil || l.CatchingUp() != nil || whatIsOn(l) != "10 is a gap (failed), 11 is a gap (missed)" {
		t.Fatalf("caught up: %q %v", whatIsOn(l), err)
	}
}

func TestNothingIsWrittenToAListThatIsntThere(t *testing.T) {
	why := errors.New("not there")
	l := Nowhere(why)
	for what, err := range map[string]error{"adding": l.Add(ForTime(hour(1), hour(1))), "dismissing": l.Dismiss([]string{"x"}, hour(1)), "catching up": l.CatchUp([]string{"x"}, hour(1))} {
		if !errors.Is(err, why) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if !l.Empty() || len(l.Due()) != 0 || len(l.Gaps()) != 0 {
		t.Error("it doesn't read as empty")
	}
}
