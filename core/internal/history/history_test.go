package history

import (
	"errors"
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
	if all[1].ID != "standup/2026-11-19T092022" || all[1].ToolCalls != 6 || all[1].CostUSD != 0.12 {
		t.Fatalf("summary: %+v", all[1])
	}
	if got, _ := List(dir, Filter{Hook: "standup", Since: t0.Add(-time.Hour)}); len(got) != 1 || got[0].Hook != "standup" {
		t.Fatalf("routine + since filter: %+v", got)
	}
	if got, _ := List(dir, Filter{Limit: 1}); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}

	e, err := Get(dir, "standup/2026-11-19T092022")
	if err != nil || e.Result.Text != "couldn't post" || e.Inputs["today"] != "Thursday 2026-11-19" {
		t.Fatalf("get: %+v %v", e, err)
	}
	if _, err := Get(dir, "standup/2020-01-01T000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	for _, bad := range []string{"standup", "../x/y", "standup/../../etc", `a\b/2026-11-19T092022`, "*/2026-11-19T092022"} {
		if _, err := Get(dir, bad); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%q should be rejected as a malformed id, got %v", bad, err)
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
	if err := Prune(dir, Retention{Before: local.Add(30 * time.Minute), Most: 2, Keeps: func(hook string) time.Time { return window[hook] }}); err != nil {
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
	if err := Save(dir, Entry{Run: runstatus.Run{ID: "triage/x", Hook: "triage", StartedAt: t0, Outcome: runstatus.OutcomeSuccess}, Events: evs}); err != nil {
		t.Fatal(err)
	}
	e, err := Get(dir, "triage/x")
	if err != nil || len(e.Events)+e.EventsNotKept != 40 || e.EventsNotKept == 0 || e.Events[len(e.Events)-1].ID != "39" {
		t.Fatalf("%v: kept %d, not kept %d", err, len(e.Events), e.EventsNotKept)
	}
}

func TestAPageReadsOnlyItsRuns(t *testing.T) {
	dir := t.TempDir()
	for i := range 50 {
		if err := Save(dir, Entry{Run: runstatus.Run{Hook: "standup", StartedAt: t0.Add(time.Duration(i) * time.Minute), Outcome: runstatus.OutcomeSuccess}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{stamp(t0), stamp(t0.Add(10 * time.Minute))} {
		if err := os.WriteFile(filepath.Join(dir, "standup", name+".json"), []byte("not a run"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ListPage(dir, Filter{Hook: "standup", Limit: 20}, "")
	if err != nil || len(p.Runs) != 20 || !p.More {
		t.Fatalf("a page read an unreadable run outside it: %v %+v", err, p)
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
	if _, err := ListPage(dir, Filter{Hook: "digest", Limit: 2}, first.Next); err == nil || err.Error() != first.Next+" is a run of standup, not of digest" {
		t.Fatalf("another routine's run: %v", err)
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
		if _, err := Get(dir, id); !errors.Is(err, ErrNotFound) {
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
	if ids[0] != "quick/2026-11-20T090000" || ids[1] != "quick/2026-11-20T090000.000000001" || ids[2] != "quick/2026-11-20T090000.000000002" {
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
	if all, _ := List(dir, Filter{}); all[0].ID != "quick/2026-11-20T090000.000000003" || all[3].ID != ids[0] {
		t.Fatalf("not newest first: %+v", all)
	}
	if _, err := Get(dir, "quick/2026-11-19T092022"); err != nil {
		t.Fatalf("an older ID: %v", err)
	}
}

func TestGapsClosedForGoodAndZones(t *testing.T) {
	dir := t.TempDir()
	at := t0.Add(-time.Hour)
	save := func(e Entry) {
		t.Helper()
		if err := Save(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	ev := []occurrence.Observed{{ID: "42", Stream: "mail", At: at}}
	save(Entry{Run: runstatus.Run{Hook: "triage", Origin: "event", For: &at, Occurrence: "mail:42", StartedAt: at, Outcome: runstatus.OutcomeSuccess}, Events: ev})
	save(Entry{Run: runstatus.Run{Hook: "triage", Origin: "event", For: &at, Occurrence: "mail:42", StartedAt: t0, Outcome: runstatus.OutcomeMissed}, Events: ev})
	if gaps, err := Gaps(dir, "triage", t0.AddDate(0, 0, -14), nil); err != nil || len(gaps) != 0 {
		t.Fatalf("hook: %+v %v", gaps, err)
	}
	if ok, err := Recorded(dir, "triage", "mail:42", at.Add(-Day)); err != nil || !ok {
		t.Fatalf("recorded: %v %v", ok, err)
	}

	paris := time.FixedZone("Paris", 3600)
	if occurrence.Key(at.In(paris)) != occurrence.Key(at) || occurrence.Key(at) != at.UTC().Format(time.RFC3339) {
		t.Fatalf("not UTC: %s", occurrence.Key(at.In(paris)))
	}

}

func TestDismiss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sheet.json")
	if r, err := Dismissed(path); err != nil || len(r) != 0 {
		t.Fatalf("%v %v", r, err)
	}
	if err := Dismiss(path, []string{"a"}, t0.Add(-48*time.Hour), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := Dismiss(path, []string{"b"}, t0, t0.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r, err := Dismissed(path); err != nil || len(r) != 1 || !r["b"].Equal(t0) {
		t.Fatalf("%v %v", r, err)
	}
}

func TestGaps(t *testing.T) {
	dir := t.TempDir()
	day := func(d int) time.Time { return t0.AddDate(0, 0, d) }
	rec := func(occ time.Time, started time.Time, o runstatus.Outcome) {
		t.Helper()
		if err := Save(dir, Entry{Run: runstatus.Run{Hook: "timesheet", Origin: "schedule", For: &occ, Occurrence: occurrence.Key(occ), StartedAt: started, Outcome: o}}); err != nil {
			t.Fatal(err)
		}
	}
	rec(day(-20), day(-20), runstatus.OutcomeMissed)
	rec(day(-5), day(-5), runstatus.OutcomeMissed)
	rec(day(-4), day(-4), runstatus.OutcomeFailed)
	rec(day(-4), day(-1), runstatus.OutcomeSuccess)
	rec(day(-3), day(-3), runstatus.OutcomeNeedsReauth)
	rec(day(-2), day(-2), runstatus.OutcomeFailed)
	rec(day(-1), day(-1), runstatus.OutcomeStopped)
	rec(day(0), day(0), runstatus.OutcomeSuccess)
	gaps, err := Gaps(dir, "timesheet", day(-14), map[string]time.Time{occurrence.Key(day(-2)): t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) != 3 || !gaps[0].At.Equal(day(-5)) || gaps[0].Outcome != runstatus.OutcomeMissed ||
		!gaps[1].At.Equal(day(-3)) || gaps[1].Outcome != runstatus.OutcomeNeedsReauth || gaps[1].Run == "" || gaps[2].Outcome != runstatus.OutcomeStopped {
		t.Fatalf("gaps: %+v", gaps)
	}
	ev := Entry{Run: runstatus.Run{Hook: "triage", Origin: "event", For: &t0, Occurrence: "mail:e1", StartedAt: t0, Outcome: runstatus.OutcomeFailed}, Events: []occurrence.Observed{{ID: "e1", Stream: "mail", At: t0}}}
	if err := Save(dir, ev); err != nil {
		t.Fatal(err)
	}
	old := day(-20)
	if err := Save(dir, Entry{Run: runstatus.Run{Hook: "triage", Origin: "event", For: &old, Occurrence: "mail:e0", StartedAt: t0, Outcome: runstatus.OutcomeFailed}, Events: []occurrence.Observed{{ID: "e0", Stream: "mail", At: old}}}); err != nil {
		t.Fatal(err)
	}
	if gaps, err := Gaps(dir, "triage", day(-14), nil); err != nil || len(gaps) != 1 || gaps[0].Occurrence != "mail:e1" {
		t.Fatalf("a hook's gaps: %+v %v", gaps, err)
	}
}
