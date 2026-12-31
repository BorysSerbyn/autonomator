package engine

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func formerly(t *testing.T, folder string, at time.Time, what any) {
	t.Helper()
	writeFile(t, filepath.Join(folder, archive.Stamp(at)+".json"), string(ok(json.Marshal(what))(t)))
}

func whatWaits(t *testing.T, a *App, name string) (waits []string) {
	t.Helper()
	for _, i := range ok(a.Layout.formerList(name))(t).Kept() {
		waits = append(waits, i.Key())
	}
	slices.Sort(waits)
	return waits
}

func TestWhatAnEarlierVersionLeftOpenOnRecordIsAnItemAndOnlyWhatBeganStays(t *testing.T) {
	a := testApp(t)
	due := time.Now().Truncate(time.Hour).Add(-time.Hour)
	came := occurrence.Observed{ID: "1", Type: "meeting.started", Stream: "cal", At: due}
	formerly(t, a.Layout.formerWaits("sheet"), due, map[string]any{"since": due, "events": []occurrence.Observed{came}})
	runs := ok(history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{}))(t)
	record := func(occ occurrence.Actual, run runstatus.Run) {
		if _, err := runs.Append(entryFor(occ, run)); err != nil {
			t.Fatal(err)
		}
	}
	queued := func(occ occurrence.Actual, after time.Duration) {
		at := due.Add(after)
		record(occ, runstatus.Run{StartedAt: at, QueuedAt: &at, Outcome: runstatus.OutcomeQueued})
	}
	queued(occurrence.Of("sheet", occurrence.OnEvent, came), time.Second)
	queued(occurrence.At("sheet", occurrence.OnEvent, due), 2*time.Second)
	queued(occurrence.At("sheet", occurrence.Manual, due.Add(3*time.Second)), 3*time.Second)
	queued(occurrence.At("sheet", occurrence.CatchUp, due.Add(-time.Hour)), 4*time.Second)
	began := occurrence.Observed{ID: "0", Type: "meeting.started", Stream: "cal", At: due}
	record(occurrence.Of("sheet", occurrence.OnEvent, began), runstatus.Run{StartedAt: due, Deadline: &due, Outcome: runstatus.OutcomeRunning})
	stopped := due.Add(5 * time.Second)
	record(occurrence.At("sheet", occurrence.OnEvent, due), runstatus.Run{StartedAt: stopped, FinishedAt: &stopped, Outcome: runstatus.OutcomeMissed})
	for range 2 {
		if err := whatWaitedIsAList(a, nil); err != nil {
			t.Fatal(err)
		}
	}
	if waits := whatWaits(t, a, "sheet"); !slices.Equal(waits, []string{occurrence.Key(due), "cal:0", "cal:1"}) {
		t.Fatalf("what waits: %v", waits)
	}
	if left := ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t); len(left) != 3 || left[1].Origin != occurrence.Manual || left[2].Outcome != runstatus.OutcomeRunning {
		t.Fatalf("still on record as waiting: %+v", left)
	}
}

func TestAnItemOfAnEarlierVersionThatCantBeReadStaysAndIsSaid(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	formerly(t, a.Layout.formerWaits("sheet"), now, map[string]any{"since": now, "time": now.Truncate(time.Hour)})
	bad := filepath.Join(a.Layout.formerWaits("sheet"), archive.Stamp(now.Add(time.Second))+".json")
	writeFile(t, bad, "{")
	if err := whatWaitedIsAList(a, nil); err == nil || !strings.Contains(err.Error(), "sheet") {
		t.Fatalf("said: %v", err)
	}
	if waits := whatWaits(t, a, "sheet"); len(waits) != 1 || !exists(bad) {
		t.Fatalf("what waits: %v; the bad one's still there: %v", waits, exists(bad))
	}
}

func TestAGapOfAnEarlierVersionThatCantBeReadStaysUntilItsMended(t *testing.T) {
	a := testApp(t)
	first, second := time.Now().Truncate(time.Hour).Add(-3*time.Hour), time.Now().Truncate(time.Hour).Add(-2*time.Hour)
	gap := func(at time.Time) map[string]any {
		return map[string]any{"at": at, "occurrence": occurrence.Key(at), "origin": occurrence.OnEvent, "outcome": runstatus.OutcomeMissed}
	}
	formerly(t, a.Layout.formerGaps("sheet"), first, gap(first))
	bad := filepath.Join(a.Layout.formerGaps("sheet"), archive.Stamp(second)+".json")
	writeFile(t, bad, "{")
	missed := func() int { return len(ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t)) }
	if err := theToDoListIsGone(&App{Layout: a.Layout}, nil); err == nil || !strings.Contains(err.Error(), bad) || !exists(bad) || missed() != 1 {
		t.Fatalf("said: %v, the bad one's still there: %v, %d lines", err, exists(bad), missed())
	}
	formerly(t, a.Layout.formerGaps("sheet"), second, gap(second))
	if err := theToDoListIsGone(&App{Layout: a.Layout}, nil); err != nil || exists(bad) || missed() != 2 {
		t.Fatalf("mended: %v, it's still there: %v, %d lines", err, exists(bad), missed())
	}
}
