package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/waits"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWhatAnEarlierVersionLeftOpenOnRecordIsAnItemAndOnlyWhatBeganStays(t *testing.T) {
	a := testApp(t)
	due := time.Now().Truncate(time.Hour).Add(-time.Hour)
	came := occurrence.Observed{ID: "1", Type: "meeting.started", Stream: "cal", At: due}
	if _, err := ok(waits.Open(a.Layout.Waiting("sheet")))(t).Add(came, due); err != nil {
		t.Fatal(err)
	}
	runs := ok(history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{}))(t)
	queued := func(occ occurrence.Actual, after time.Duration) {
		at := due.Add(after)
		e := entryFor(occ, runstatus.Run{StartedAt: at, QueuedAt: &at, Outcome: runstatus.OutcomeQueued})
		if _, err := runs.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	queued(occurrence.Of("sheet", occurrence.OnEvent, came), time.Second)
	queued(occurrence.At("sheet", occurrence.OnEvent, due), 2*time.Second)
	queued(occurrence.At("sheet", occurrence.Manual, due.Add(3*time.Second)), 3*time.Second)
	began := occurrence.Observed{ID: "0", Type: "meeting.started", Stream: "cal", At: due}
	if _, err := runs.Append(entryFor(occurrence.Of("sheet", occurrence.OnEvent, began), runstatus.Run{StartedAt: due, Deadline: &due, Outcome: runstatus.OutcomeRunning})); err != nil {
		t.Fatal(err)
	}
	stopped := due.Add(4 * time.Second)
	if _, err := runs.Append(entryFor(occurrence.At("sheet", occurrence.OnEvent, due), runstatus.Run{StartedAt: stopped, FinishedAt: &stopped, Outcome: runstatus.OutcomeMissed})); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := a.Layout.itsOpenRunsAreItems("sheet"); err != nil {
			t.Fatal(err)
		}
	}
	waiting := ok(waits.Open(a.Layout.Waiting("sheet")))(t)
	forTheTime := slices.ContainsFunc(waiting.Runs(), func(r waits.Run) bool { return r.Time != nil && r.Time.Equal(due) })
	if len(waiting.Runs()) != 3 || !waiting.Holds(came) || !waiting.Holds(began) || !forTheTime {
		t.Fatalf("what waits: %+v", waiting.Runs())
	}
	if left := ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t); len(left) != 3 || left[1].Origin != occurrence.Manual || left[2].Outcome != runstatus.OutcomeRunning {
		t.Fatalf("still on record as waiting: %+v", left)
	}
}
