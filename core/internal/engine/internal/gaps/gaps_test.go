package gaps

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var t0 = time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)

func hour(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func ran(h int, origin string, outcome runstatus.Outcome) runstatus.Run {
	at := hour(h)
	return runstatus.Run{ID: fmt.Sprintf("sheet/%d", h), Origin: origin, For: &at, Occurrence: occurrence.Key(at), StartedAt: at.Add(time.Minute), Outcome: outcome}
}

func shown(gs []runstatus.Gap) string {
	var out []string
	for _, g := range gs {
		out = append(out, fmt.Sprintf("%s/%s/%s", g.At.Format("15"), g.Origin, g.Outcome))
	}
	return strings.Join(out, " ")
}

func TestTheRule(t *testing.T) {
	o := Since(hour(-1))
	for h := range 8 {
		o.Due(hour(h), occurrence.StoredClock)
	}
	o.Due(hour(-5), occurrence.Backfill)
	o.Ran(ran(-2, occurrence.StoredClock, runstatus.OutcomeFailed))
	o.Ran(ran(0, occurrence.StoredClock, runstatus.OutcomeFailed))
	o.Ran(ran(1, occurrence.StoredClock, runstatus.OutcomeSuccess))
	o.Ran(ran(1, occurrence.CatchUp, runstatus.OutcomeFailed))
	o.Ran(ran(2, occurrence.Manual, runstatus.OutcomeFailed))
	o.Ran(ran(3, occurrence.CatchUp, runstatus.OutcomeStopped))
	o.Ran(ran(4, occurrence.StoredClock, runstatus.OutcomeNeedsReauth))
	o.Ran(ran(4, occurrence.StoredClock, runstatus.OutcomeSuccess))
	o.Ran(ran(5, occurrence.Manual, runstatus.OutcomeSuccess))
	o.Dismiss([]string{occurrence.Key(hour(6))})
	now := hour(7).Add(30 * time.Minute)
	want := "04/backfill/ 09/schedule/failed 11/schedule/failed 12/schedule/stopped"
	if got := shown(o.Shown(now, 14*24*time.Hour, time.Hour, nil)); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if got := shown(o.Shown(now.Add(time.Hour), 14*24*time.Hour, time.Hour, nil)); got != want+" 16/schedule/missed" {
		t.Fatalf("its newest occurrence, once it can't run any more: %s", got)
	}
	running := ran(7, occurrence.StoredClock, runstatus.OutcomeRunning)
	if got := shown(o.Shown(now.Add(time.Hour), 14*24*time.Hour, time.Hour, &running)); got != want {
		t.Fatalf("while it runs: %s", got)
	}
	if got := shown(o.Shown(now, 5*time.Hour, time.Hour, nil)); got != "04/backfill/ 12/schedule/stopped" {
		t.Fatalf("past its window, its backfilled ones kept: %s", got)
	}
}

func TestTheNewestThousand(t *testing.T) {
	o := Since(hour(-2000))
	for h := range runstatus.MaxGaps + 10 {
		o.Due(hour(-h), occurrence.Backfill)
	}
	if got := o.Shown(hour(0), time.Hour, time.Hour, nil); len(got) != runstatus.MaxGaps || !got[0].At.Equal(hour(-runstatus.MaxGaps+1)) {
		t.Fatalf("%d, the oldest %s", len(got), got[0].At)
	}
	if o.Closed(occurrence.Key(hour(-runstatus.MaxGaps-5)), hour(-runstatus.MaxGaps-5)) || o.Closed(occurrence.Key(hour(-3)), hour(-3)) {
		t.Fatal("one dropped for the count, or one open, counts as closed")
	}
	o.Ran(runstatus.Run{Occurrence: occurrence.Key(hour(-3)), Outcome: runstatus.OutcomeSuccess})
	if !o.Closed(occurrence.Key(hour(-3)), hour(-3)) {
		t.Fatal("a success didn't close it")
	}
}
