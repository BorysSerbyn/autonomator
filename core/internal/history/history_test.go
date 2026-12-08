package history

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

var t0 = time.Date(2026, 11, 19, 9, 20, 22, 0, time.UTC)

func TestSaveListGet(t *testing.T) {
	dir := t.TempDir()
	fin := t0.Add(time.Minute)
	runs := []Entry{
		{Routine: "standup", Trigger: "schedule", StartedAt: t0, FinishedAt: &fin, Outcome: runstatus.OutcomeFailed,
			Reason: "send_message failed", Inputs: map[string]any{"today": "Thursday 2026-11-19"},
			Result: &agent.Result{ToolCalls: 6, CostUSD: 0.12, Text: "couldn't post"}},
		{Routine: "digest", Trigger: "manual", StartedAt: t0.Add(time.Hour), Outcome: runstatus.OutcomeSuccess},
		{Routine: "standup", Trigger: "schedule", StartedAt: t0.Add(-24 * time.Hour), Outcome: runstatus.OutcomeMissed},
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
	if len(all) != 3 || all[0].Routine != "digest" || all[2].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("newest first: %+v", all)
	}
	if all[1].ID != "standup/2026-11-19T092022" || all[1].ToolCalls != 6 || all[1].CostUSD != 0.12 {
		t.Fatalf("summary: %+v", all[1])
	}
	if got, _ := List(dir, Filter{Routine: "standup", Since: t0.Add(-time.Hour)}); len(got) != 1 || got[0].Routine != "standup" {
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
	for _, bad := range []string{"standup", "../x/y", "standup/../../etc"} {
		if _, err := Get(dir, bad); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%q should be rejected as a malformed id, got %v", bad, err)
		}
	}
}

func TestEmptyAndOldRecords(t *testing.T) {
	if got, err := List(filepath.Join(t.TempDir(), "none"), Filter{}); err != nil || len(got) != 0 {
		t.Fatalf("missing history: %v %v", got, err)
	}
	// Written before outcomes were recorded: outcome comes from the error.
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "standup"), 0o700)
	old := map[string]string{
		"2026-11-18T092000.json": `{"routine":"standup","trigger":"schedule","startedAt":"2026-11-18T09:20:00Z","finishedAt":"2026-11-18T09:21:00Z"}`,
		"2026-11-17T092000.json": `{"routine":"standup","trigger":"schedule","startedAt":"2026-11-17T09:20:00Z","error":"boom"}`,
	}
	for name, body := range old {
		_ = os.WriteFile(filepath.Join(dir, "standup", name), []byte(body), 0o600)
	}
	got, err := List(dir, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Outcome != runstatus.OutcomeSuccess || got[0].ID != "standup/2026-11-18T092000" || got[1].Outcome != runstatus.OutcomeFailed || got[1].Reason != "boom" {
		t.Fatalf("old records: %+v", got)
	}
	// Written before occurrences: when it started is its occurrence.
	if want := occurrence.Key(time.Date(2026, 11, 18, 9, 20, 0, 0, time.UTC)); got[0].Occurrence != want {
		t.Fatalf("old record's occurrence %q, want %q", got[0].Occurrence, want)
	}
}

// Per occurrence, success or dismissing it closes it, any other latest record
// is a gap, and only occurrences within the window count. A hook's
// occurrence is its event.
func TestGaps(t *testing.T) {
	dir := t.TempDir()
	day := func(d int) time.Time { return t0.AddDate(0, 0, d) }
	rec := func(occ time.Time, started time.Time, o runstatus.Outcome) {
		t.Helper()
		if err := Save(dir, Entry{Routine: "timesheet", Trigger: "schedule", For: &occ, Occurrence: occurrence.Key(occ), StartedAt: started, Outcome: o}); err != nil {
			t.Fatal(err)
		}
	}
	rec(day(-20), day(-20), runstatus.OutcomeMissed) // past the window
	rec(day(-5), day(-5), runstatus.OutcomeMissed)
	rec(day(-4), day(-4), runstatus.OutcomeFailed)
	rec(day(-4), day(-1), runstatus.OutcomeSuccess) // run by hand as of it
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
	ev := Entry{Routine: "triage", Trigger: "event", Hook: true, For: &t0, StartedAt: t0, Outcome: runstatus.OutcomeFailed,
		Events: []watchers.Event{{ID: "e1", Watcher: "mail", At: t0}}}
	if err := Save(dir, ev); err != nil {
		t.Fatal(err)
	}
	if gaps, err := Gaps(dir, "triage", day(-14), nil); err != nil || len(gaps) != 1 || gaps[0].Occurrence != "mail:e1" {
		t.Fatalf("a hook's gaps: %+v %v", gaps, err)
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	_ = Save(dir, Entry{Routine: "standup", StartedAt: t0, Outcome: runstatus.OutcomeSuccess})
	_ = Save(dir, Entry{Routine: "standup", StartedAt: t0.Add(time.Hour), Outcome: runstatus.OutcomeSuccess})
	old := filepath.Join(dir, "standup", stamp(t0)+".json")
	_ = os.Chtimes(old, t0, t0)
	if err := Prune(dir, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := List(dir, Filter{}); len(got) != 1 {
		t.Fatalf("after prune: %+v", got)
	}
	if err := Prune(filepath.Join(dir, "none"), t0); err != nil {
		t.Fatalf("pruning a missing history: %v", err)
	}
}

func TestNamesStayInTheHistory(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../x", "a/b", `a\b`, "*", "a?", "[a]", ".."} {
		if _, err := List(dir, Filter{Routine: name}); err == nil {
			t.Errorf("listed %q", name)
		}
		if _, err := Get(dir, name+"/2026-11-19T092022"); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("got %q: %v", name, err)
		}
	}
}

func TestListPage(t *testing.T) {
	dir := t.TempDir()
	for i := range 5 {
		if err := Save(dir, Entry{Routine: "standup", StartedAt: t0.Add(time.Duration(i) * time.Minute), Outcome: runstatus.OutcomeSuccess}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := ListPage(dir, Filter{Limit: 2}, "")
	if err != nil || len(first.Runs) != 2 || !first.More || first.Next != first.Runs[1].ID || first.Runs[0].StartedAt != t0.Add(4*time.Minute) {
		t.Fatalf("%v %+v", err, first)
	}
	if err := Save(dir, Entry{Routine: "standup", StartedAt: t0.Add(time.Hour), Outcome: runstatus.OutcomeSuccess}); err != nil {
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
	if all, _ := ListPage(dir, Filter{}, ""); len(all.Runs) != 6 || all.More {
		t.Fatalf("no limit: %+v", all)
	}
	if _, err := ListPage(dir, Filter{Routine: "digest", Limit: 2}, first.Next); err == nil || err.Error() != first.Next+" is a run of standup, not of digest" {
		t.Fatalf("another routine's run: %v", err)
	}
	if _, err := ListPage(dir, Filter{Limit: 2}, "standup/2020-01-01T000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown run: %v", err)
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
		if err := Save(dir, Entry{ID: id, Routine: "quick", StartedAt: at, Outcome: runstatus.OutcomeSuccess}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if ids[0] != "quick/2026-11-20T090000" || ids[1] != "quick/2026-11-20T090000.000000001" || ids[2] != "quick/2026-11-20T090000.000000002" {
		t.Fatalf("%v", ids)
	}
	if err := Save(dir, Entry{Routine: "quick", StartedAt: at, Outcome: runstatus.OutcomeSuccess}); err != nil {
		t.Fatal(err)
	}
	if l, _ := List(dir, Filter{}); len(l) != 5 {
		t.Fatalf("saved without a reservation, it took a record of its own: %d", len(l))
	}
	if err := Save(dir, Entry{ID: "other/2026-11-20T090000", Routine: "quick"}); err == nil {
		t.Fatal("saved another routine's record")
	}
	ids = append(ids, "quick/2026-11-20T090000.000000003")
	page, err := ListPage(dir, Filter{Routine: "quick", Limit: 2}, "")
	if err != nil || len(page.Runs) != 2 || page.Runs[0].ID != ids[3] || page.Runs[1].ID != ids[2] || !page.More {
		t.Fatalf("%v %+v", err, page)
	}
	rest, err := ListPage(dir, Filter{Routine: "quick"}, page.Next)
	if err != nil || len(rest.Runs) != 3 || rest.Runs[1].ID != ids[0] || rest.Runs[2].ID != "quick/2026-11-19T092022" {
		t.Fatalf("%v %+v", err, rest)
	}
	if _, err := Get(dir, "quick/2026-11-19T092022"); err != nil {
		t.Fatalf("an older ID: %v", err)
	}
}

// A success closes its occurrence for good, whatever comes after;
// occurrence keys are UTC, and one written with an offset still matches.
func TestGapsClosedForGoodAndZones(t *testing.T) {
	dir := t.TempDir()
	at := t0.Add(-time.Hour)
	save := func(e Entry) {
		t.Helper()
		if err := Save(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	ev := []watchers.Event{{ID: "42", Watcher: "mail", At: at}}
	save(Entry{Routine: "triage", Trigger: "event", Hook: true, For: &at, StartedAt: at, Outcome: runstatus.OutcomeSuccess, Events: ev})
	save(Entry{Routine: "triage", Trigger: "event", Hook: true, For: &at, StartedAt: t0, Outcome: runstatus.OutcomeMissed, Events: ev})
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
	save(Entry{Routine: "sheet", Trigger: "schedule", For: &at, Occurrence: at.In(paris).Format(time.RFC3339), StartedAt: at, Outcome: runstatus.OutcomeFailed})
	if gaps, err := Gaps(dir, "sheet", t0.AddDate(0, 0, -14), nil); err != nil || len(gaps) != 1 || gaps[0].Occurrence != occurrence.Key(at) {
		t.Fatalf("sheet: %+v %v", gaps, err)
	}
	save(Entry{Routine: "sheet", Trigger: "backfill", For: &at, Occurrence: occurrence.Key(at), StartedAt: t0.Add(time.Minute), Outcome: runstatus.OutcomeSuccess})
	if gaps, _ := Gaps(dir, "sheet", t0.AddDate(0, 0, -14), nil); len(gaps) != 0 {
		t.Fatalf("an offset key didn't match the UTC one: %+v", gaps)
	}
}

// Dismissing keeps what was dismissed since the cut-off, and adds to it.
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

// A record is read again until it has ended, and once it has, not again.
func TestEndedRecordsReadOnce(t *testing.T) {
	dir := t.TempDir()
	at := t0.Add(-time.Hour)
	e := Entry{ID: RunID("sheet", at), Routine: "sheet", Trigger: "schedule", For: &at, Occurrence: occurrence.Key(at), StartedAt: at, Outcome: runstatus.OutcomeRunning}
	read := func() Outcomes {
		t.Helper()
		o, err := ReadOutcomes(dir, "sheet", at.Add(-Day), nil)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	if err := Save(dir, e); err != nil {
		t.Fatal(err)
	}
	if o := read(); o.Latest[e.Occurrence].Outcome != runstatus.OutcomeRunning {
		t.Fatalf("running: %+v", o)
	}
	e.Outcome = runstatus.OutcomeSuccess
	if err := Save(dir, e); err != nil {
		t.Fatal(err)
	}
	if o := read(); !o.Closed[e.Occurrence] {
		t.Fatalf("ended: %+v", o)
	}
	if err := os.WriteFile(filepath.Join(dir, "sheet", strings.TrimPrefix(e.ID, "sheet/")+".json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if o := read(); !o.Closed[e.Occurrence] {
		t.Fatalf("read again: %+v", o)
	}
}
