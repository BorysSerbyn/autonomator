package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var t0 = time.Date(2026, 11, 19, 9, 20, 22, 0, time.UTC)

func TestSaveListGet(t *testing.T) {
	dir := t.TempDir()
	fin := t0.Add(time.Minute)
	runs := []Entry{
		{Run: runstatus.Run{Hook: "standup", Origin: "schedule", StartedAt: t0, FinishedAt: &fin, Outcome: runstatus.OutcomeFailed,
			Reason: "send_message failed"}, Inputs: map[string]any{"today": "Thursday 2026-11-19"},
			Result: &llm.Result{ToolCalls: 6, CostUSD: 0.12, Text: "couldn't post"}},
		{Run: runstatus.Run{Hook: "digest", Origin: "manual", StartedAt: t0.Add(time.Hour), Outcome: runstatus.OutcomeSuccess}},
		{Run: runstatus.Run{Hook: "standup", Origin: "schedule", StartedAt: t0.Add(-24 * time.Hour), Outcome: runstatus.OutcomeMissed}},
	}
	for _, e := range runs {
		if err := Save(dir, e); err != nil {
			t.Fatal(err)
		}
	}

	all, err := List(dir, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].Hook != "digest" || all[2].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("newest first: %+v", all)
	}
	if all[1].ID != "standup/2026-11-19T092022Z" || all[1].ToolCalls != 6 || all[1].CostUSD != 0.12 {
		t.Fatalf("summary: %+v", all[1])
	}
	if got, _ := List(dir, Filter{Hook: "standup", Since: t0.Add(-time.Hour)}); len(got) != 1 || got[0].Hook != "standup" {
		t.Fatalf("routine + since filter: %+v", got)
	}
	if got, _ := List(dir, Filter{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}

	e, err := Get(dir, "standup/2026-11-19T092022Z")
	if err != nil || e.Result.Text != "couldn't post" || e.Inputs["today"] != "Thursday 2026-11-19" {
		t.Fatalf("get: %+v %v", e, err)
	}
	for _, bad := range []string{"standup/2020-01-01T000000", "standup", "../x/y", "standup/../../etc", `a\b/2026-11-19T092022`, "*/2026-11-19T092022"} {
		if _, err := Get(dir, bad); err == nil {
			t.Errorf("%q was read", bad)
		}
	}
	if _, err := List(dir, Filter{Hook: "*"}); err == nil {
		t.Error("listed *")
	}
}

func TestMissingHistory(t *testing.T) {
	if got, err := List(filepath.Join(t.TempDir(), "none"), Filter{}); err != nil || len(got) != 0 {
		t.Fatalf("missing history: %v %v", got, err)
	}
}

func TestPruneKeepsByAgeAndCountButNeverInsideTheCatchUpWindow(t *testing.T) {
	dir := t.TempDir()
	local := t0.Local()
	for i := range 6 {
		for _, hook := range []string{"standup", "digest"} {
			if err := Save(dir, Entry{Run: runstatus.Run{Hook: hook, StartedAt: local.Add(time.Duration(i) * time.Hour), Outcome: runstatus.OutcomeSuccess}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	window := map[string]time.Time{"standup": local.Add(90 * time.Minute)}
	if err := Prune(dir, Retention{Before: local.Add(30 * time.Minute), Most: 2, CatchUpFrom: func(hook string) time.Time { return window[hook] }}); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(dir, Filter{Hook: "standup"}); len(got) != 4 || !got[3].StartedAt.Equal(local.Add(2*time.Hour)) {
		t.Fatalf("its catch-up window kept: %+v", got)
	}
	if got, _ := List(dir, Filter{Hook: "digest"}); len(got) != 2 || !got[1].StartedAt.Equal(local.Add(4*time.Hour)) {
		t.Fatalf("the newest 2 kept: %+v", got)
	}
}

func TestABatchKeepsItsNewestEvents(t *testing.T) {
	dir := t.TempDir()
	var evs []occurrence.Observed
	for i := range 40 {
		evs = append(evs, occurrence.Observed{ID: fmt.Sprint(i), Stream: "mail", At: t0, Data: map[string]any{"body": strings.Repeat("x", 10<<10)}})
	}
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "triage", StartedAt: t0, Outcome: runstatus.OutcomeSuccess}, Events: evs}); err != nil {
		t.Fatal(err)
	}
	e, err := Get(dir, RunID("triage", t0))
	if err != nil || len(e.Events)+e.EventsNotKept != 40 || e.EventsNotKept == 0 || e.Events[len(e.Events)-1].ID != "39" {
		t.Fatalf("%v: kept %d, not kept %d", err, len(e.Events), e.EventsNotKept)
	}
	huge := occurrence.Observed{ID: "big", Stream: "mail", At: t0, Data: map[string]any{"body": strings.Repeat("x", EventsCap)}}
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "triage", StartedAt: t0.Add(time.Second), Outcome: runstatus.OutcomeSuccess}, Events: append(evs, huge)}); err != nil {
		t.Fatal(err)
	}
	if e, err := Get(dir, RunID("triage", t0.Add(time.Second))); err != nil || len(e.Events) != 1 || e.Events[0].ID != "big" || e.EventsNotKept != 40 {
		t.Fatalf("its newest event, past the cap alone: %v %+v", err, e.EventsNotKept)
	}
}

func TestAPageReadsOnlyItsRuns(t *testing.T) {
	dir := t.TempDir()
	for i := range 50 {
		if err := Save(dir, Entry{Run: runstatus.Run{Hook: "standup", StartedAt: t0.Add(time.Duration(i) * time.Minute), Outcome: runstatus.OutcomeSuccess}}); err != nil {
			t.Fatal(err)
		}
	}
	broken := []string{RunID("standup", t0), RunID("standup", t0.Add(29*time.Minute))}
	for _, path := range []string{broken[0] + ".json", broken[1] + ".json", ".DS_Store", "standup/.DS_Store"} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte("not a run"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ListPage(dir, Filter{Limit: 20}, "")
	if err != nil || len(p.Runs) != 20 || !p.More {
		t.Fatalf("a page read a file outside it: %v %+v", err, p)
	}
	if p, err := ListPage(dir, Filter{Limit: 48}, ""); err != nil || len(p.Runs) != 48 || p.More {
		t.Fatalf("a page with only broken records past it: %v %d %v", err, len(p.Runs), p.More)
	}
	if all, err := List(dir, Filter{}); err != nil || len(all) != 48 {
		t.Fatalf("a broken record failed the list, or was listed: %v %d", err, len(all))
	}
	read := 0
	if err := Scan(dir, "", time.Time{}, func(Summary) { read++ }); read != 48 || err == nil || !strings.Contains(err.Error(), broken[0]) || !strings.Contains(err.Error(), broken[1]) {
		t.Fatalf("a scan read %d, and said: %v", read, err)
	}
}

func TestListPage(t *testing.T) {
	dir := t.TempDir()
	for i := range 5 {
		if err := Save(dir, Entry{Run: runstatus.Run{Hook: "standup", StartedAt: t0.Add(time.Duration(i) * time.Minute), Outcome: runstatus.OutcomeSuccess}}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := ListPage(dir, Filter{Limit: 2}, "")
	if err != nil || len(first.Runs) != 2 || !first.More || first.Next != first.Runs[1].ID || first.Runs[0].StartedAt != t0.Add(4*time.Minute) {
		t.Fatalf("%v %+v", err, first)
	}
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "standup", StartedAt: t0.Add(time.Hour), Outcome: runstatus.OutcomeSuccess}}); err != nil {
		t.Fatal(err)
	}
	second, err := ListPage(dir, Filter{Limit: 2}, first.Next)
	if err != nil || len(second.Runs) != 2 || !second.More || second.Runs[0].StartedAt != t0.Add(2*time.Minute) {
		t.Fatalf("a new run moved the page: %v %+v", err, second)
	}
	last, err := ListPage(dir, Filter{Limit: 2}, second.Next)
	if err != nil || len(last.Runs) != 1 || last.More || last.Next != "" {
		t.Fatalf("%v %+v", err, last)
	}
	if err := os.Remove(filepath.Join(dir, second.Next+".json")); err != nil {
		t.Fatal(err)
	}
	if again, err := ListPage(dir, Filter{Limit: 2}, second.Next); err != nil || len(again.Runs) != 1 || again.Runs[0].ID != last.Runs[0].ID {
		t.Fatalf("the page after a run pruned since: %v %+v", err, again)
	}
}

func TestRunsStartedTogetherKeepTheirRecords(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "quick"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quick", "2026-11-19T092022.json"),
		[]byte(`{"id": "quick/2026-11-19T092022", "routine": "quick", "startedAt": "2026-11-19T09:20:22Z", "outcome": "success"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var ids []string
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	for range 3 {
		id, err := Reserve(dir, "quick", at)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Get(dir, id); err == nil || !strings.Contains(err.Error(), "no such run") {
			t.Fatalf("a reserved record: %v", err)
		}
		if l, _ := List(dir, Filter{}); len(l) != 1+len(ids) {
			t.Fatalf("a reserved record listed: %+v", l)
		}
		if err := Save(dir, Entry{Run: runstatus.Run{ID: id, Hook: "quick", StartedAt: at, Outcome: runstatus.OutcomeSuccess}}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if ids[0] != "quick/2026-11-20T090000Z" || ids[1] != "quick/2026-11-20T090000.000000001Z" || ids[2] != "quick/2026-11-20T090000.000000002Z" {
		t.Fatalf("%v", ids)
	}
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "quick", StartedAt: at, Outcome: runstatus.OutcomeSuccess}}); err != nil {
		t.Fatal(err)
	}
	if l, _ := List(dir, Filter{}); len(l) != 5 {
		t.Fatalf("saved without a reservation, it took a record of its own: %d", len(l))
	}
	if err := Save(dir, Entry{Run: runstatus.Run{ID: "other/2026-11-20T090000", Hook: "quick"}}); err == nil {
		t.Fatal("saved another routine's record")
	}
	if all, _ := List(dir, Filter{}); all[0].ID != "quick/2026-11-20T090000.000000003Z" || all[3].ID != ids[0] {
		t.Fatalf("not newest first: %+v", all)
	}
	if _, err := Get(dir, "quick/2026-11-19T092022"); err != nil {
		t.Fatalf("an older ID: %v", err)
	}
}

func TestAScanStartsAtItsTime(t *testing.T) {
	dir := t.TempDir()
	at := t0.Add(200 * time.Millisecond)
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "triage", Occurrence: "mail:42", StartedAt: at, Outcome: runstatus.OutcomeMissed}}); err != nil {
		t.Fatal(err)
	}
	for from, want := range map[time.Time]int{at: 1, at.Add(500 * time.Millisecond): 0} {
		read := 0
		if err := Scan(dir, "triage", from, func(Summary) { read++ }); err != nil || read != want {
			t.Errorf("from %s: read %d, %v", from.Format(time.StampMilli), read, err)
		}
	}
}
