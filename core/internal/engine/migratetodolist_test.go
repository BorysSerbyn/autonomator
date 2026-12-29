package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func formerly(t *testing.T, folder string, at time.Time, what any) {
	t.Helper()
	writeFile(t, filepath.Join(folder, archive.Stamp(at)+".json"), string(ok(json.Marshal(what))(t)))
}

func whatIsLeft(t *testing.T, a *App, name string) (waits []string, gaps []runstatus.Gap) {
	t.Helper()
	items := ok(todo.Open(a.Layout.ToDo(name)))(t)
	for _, i := range items.Waiting() {
		waits = append(waits, i.Key())
	}
	slices.Sort(waits)
	return waits, items.Gaps()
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
		if err := whatsLeftToRunIsAList(a, nil); err != nil {
			t.Fatal(err)
		}
	}
	if waits, gaps := whatIsLeft(t, a, "sheet"); !slices.Equal(waits, []string{occurrence.Key(due), "cal:0", "cal:1"}) || len(gaps) != 0 {
		t.Fatalf("what waits: %v, and its gaps: %+v", waits, gaps)
	}
	if left := ok(history.List(a.Layout.History(), history.Filter{Hook: "sheet"}))(t); len(left) != 3 || left[1].Origin != occurrence.Manual || left[2].Outcome != runstatus.OutcomeRunning {
		t.Fatalf("still on record as waiting: %+v", left)
	}
}

func TestWhatWaitedAndTheGapsOfAnEarlierVersionAreOneListWhereverItWasCutOff(t *testing.T) {
	hour := time.Now().Truncate(time.Hour)
	ago := func(h int) time.Time { return hour.Add(-time.Duration(h) * time.Hour) }
	events := []occurrence.Observed{{ID: "1", Type: "started", Stream: "cal", At: ago(9)}, {ID: "2", Type: "started", Stream: "cal", At: ago(8)}}
	fill := func(t *testing.T, a *App) {
		formerly(t, a.Layout.formerWaits("sheet"), ago(1), map[string]any{"since": ago(1), "time": ago(1)})
		formerly(t, a.Layout.formerWaits("sheet"), ago(2), map[string]any{"since": ago(2), "events": []occurrence.Observed{{ID: "3", Type: "started", Stream: "cal", At: ago(2)}}})
		failed := entryFor(occurrence.Of("sheet", occurrence.OnEvent, events...), runstatus.Run{StartedAt: ago(8), FinishedAt: new(ago(7)), Outcome: runstatus.OutcomeFailed, Reason: "it broke"})
		failed = ok(ok(history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{}))(t).Append(failed))(t)
		gap := func(h int, more map[string]any) {
			g := map[string]any{"occurrence": occurrence.Key(ago(h)), "at": ago(h), "origin": "schedule", "outcome": "missed", "reason": "not run"}
			for k, v := range more {
				g[k] = v
			}
			formerly(t, a.Layout.formerGaps("sheet"), ago(h), g)
		}
		gap(8, map[string]any{"occurrence": "cal:2", "origin": "event", "outcome": "failed", "reason": "it broke", "run": failed.ID})
		gap(7, map[string]any{"occurrence": "cal:gone", "origin": "event", "outcome": "failed", "run": "sheet/2020-01-01T000000Z"})
		gap(6, map[string]any{"catchUp": map[string]any{"startedAt": ago(0)}})
		gap(5, map[string]any{"catchUp": map[string]any{"startedAt": ago(0), "ran": true}, "closed": ago(0)})
		gap(4, map[string]any{"closed": ago(0), "dismissed": true})
		gap(3, map[string]any{"closed": ago(0)})
		writeFile(t, a.Layout.StateOf("automation:sheet"), `{"here": true, "clock": {"heard": "2026-12-01T09:00:00Z"}}`)
	}
	whole := testApp(t)
	fill(t, whole)
	if err := whatsLeftToRunIsAList(whole, nil); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, a *App) {
		t.Helper()
		waits, gaps := whatIsLeft(t, a, "sheet")
		var kept []string
		for _, g := range gaps {
			kept = append(kept, g.Occurrence+" "+string(g.Outcome))
		}
		if want := []string{occurrence.Key(ago(1)), "cal:3"}; !slices.Equal(waits, want) {
			t.Errorf("what waits: %v, want %v", waits, want)
		}
		if want := []string{"cal:2 failed", "cal:gone failed", occurrence.Key(ago(6)) + " missed"}; !slices.Equal(kept, want) {
			t.Errorf("its gaps: %v, want %v", kept, want)
		}
		items := ok(todo.Open(a.Layout.ToDo("sheet")))(t)
		if c := items.CatchingUp(); c == nil || c.Done != 1 || c.Left != 1 {
			t.Errorf("its catch-up: %+v", c)
		}
		all := ok(items.All())(t)
		if len(all) != 7 || !slices.ContainsFunc(all, func(i todo.Item) bool { return i.Gap != nil && i.Gap.Dismissed }) {
			t.Errorf("%d in all: %+v", len(all), all)
		}
		if i := slices.IndexFunc(all, func(i todo.Item) bool { return i.Key() == "cal:2" }); i < 0 || len(all[i].Events) != 2 {
			t.Errorf("the batch's gap doesn't name both its events: %+v", all)
		}
		if exists(a.Layout.formerGaps("")) || exists(a.Layout.formerWaits("")) {
			t.Error("the former folders are still there")
		}
		state, place := mustRead(t, a.Layout.StateOf("automation:sheet")), mustRead(t, a.Layout.StateOf("to-do:sheet"))
		if strings.Contains(state, "clock") || !strings.Contains(state, "here") || !strings.Contains(place, "2026-12-01") {
			t.Errorf("its place on the clock: %s in the automation's, %s in the list's", state, place)
		}
	}
	check(t, whole)

	cut := testApp(t)
	fill(t, cut)
	var former []string
	for _, folder := range []string{cut.Layout.formerWaits("sheet"), cut.Layout.formerGaps("sheet")} {
		for _, f := range ok(os.ReadDir(folder))(t) {
			former = append(former, filepath.Join(folder, f.Name()))
		}
	}
	was := map[string]string{cut.Layout.StateOf("automation:sheet"): mustRead(t, cut.Layout.StateOf("automation:sheet"))}
	for _, path := range former {
		was[path] = mustRead(t, path)
	}
	if err := whatsLeftToRunIsAList(cut, nil); err != nil {
		t.Fatal(err)
	}
	for path, text := range was {
		writeFile(t, path, text)
		if err := whatsLeftToRunIsAList(cut, nil); err != nil {
			t.Fatal(err)
		}
		check(t, cut)
	}
}

func TestAnItemOfAnEarlierVersionThatCantBeReadStaysAndIsSaid(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	formerly(t, a.Layout.formerWaits("sheet"), now, map[string]any{"since": now, "time": now.Truncate(time.Hour)})
	bad := filepath.Join(a.Layout.formerWaits("sheet"), archive.Stamp(now.Add(time.Second))+".json")
	writeFile(t, bad, "{")
	if err := whatsLeftToRunIsAList(a, nil); err == nil || !strings.Contains(err.Error(), "sheet") {
		t.Fatalf("said: %v", err)
	}
	if waits, _ := whatIsLeft(t, a, "sheet"); len(waits) != 1 || !exists(bad) {
		t.Fatalf("what waits: %v; the bad one's still there: %v", waits, exists(bad))
	}
}
