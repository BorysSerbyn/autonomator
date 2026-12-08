package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trigger"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func writeGapsRoutine(t *testing.T, a *App, name, front string) Runnable {
	t.Helper()
	rd := a.Layout.Routines()
	if err := os.MkdirAll(rd, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rd, name+".prompt"), []byte("---\n"+front+"---\nhi"), 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := a.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func entryOf(t *testing.T, a *App, name string) runstatus.Routine {
	t.Helper()
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	return s.Entry(name)
}

// A later success leaves the earlier misses and failures as gaps (yellow)
// when runs stand alone, and not when they supersede; a run by hand as of
// an occurrence closes it, and so does dismissing it, one or all.
func TestGapsByEachRun(t *testing.T) {
	a := testApp(t)
	const sched = "automator.schedule: \"0 9 * * *\"\n"
	sheet := writeGapsRoutine(t, a, "timesheet", sched+"automator.each-run: stands-alone\n")
	login := writeGapsRoutine(t, a, "login", sched)
	today := time.Now()
	slot := func(d int) time.Time {
		day := today.AddDate(0, 0, d)
		return time.Date(day.Year(), day.Month(), day.Day(), 9, 0, 0, 0, time.Local)
	}
	for _, name := range []string{"timesheet", "login"} {
		recordRun(a, name, trigger.New(trigger.Schedule, slot(-3)), runstatus.Run{StartedAt: slot(-3), Outcome: runstatus.OutcomeMissed}, nil)
		recordRun(a, name, trigger.New(trigger.Schedule, slot(-2)), runstatus.Run{StartedAt: slot(-2), Outcome: runstatus.OutcomeFailed}, nil)
		recordRun(a, name, trigger.New(trigger.Schedule, slot(-1)), runstatus.Run{StartedAt: slot(-1), Outcome: runstatus.OutcomeStopped}, nil)
		recordRun(a, name, trigger.New(trigger.Schedule, slot(-20)), runstatus.Run{StartedAt: slot(-20), Outcome: runstatus.OutcomeFailed}, nil)
		recordRun(a, name, trigger.New(trigger.Schedule, slot(0)), runstatus.Run{StartedAt: slot(0), Outcome: runstatus.OutcomeSuccess}, nil)
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 3 || !e.OldestGap.At.Equal(slot(-3)) || e.Health != runstatus.HealthAttention {
		t.Fatalf("stands alone: %+v", e)
	}
	if e := entryOf(t, a, "login"); e.Gaps != 0 || e.Health != runstatus.HealthOK {
		t.Fatalf("supersedes: %+v", e)
	}
	if e, _ := history.Get(a.Layout.History(), entryOf(t, a, "timesheet").OldestGap.Run); e.Occurrence != history.OccurrenceAt(slot(-3)) {
		t.Fatalf("occurrence recorded: %q", e.Occurrence)
	}

	recordRun(a, "timesheet", trigger.New(trigger.Backfill, slot(-3)), runstatus.Run{StartedAt: today, Outcome: runstatus.OutcomeSuccess}, nil)
	if gaps, _ := a.Gaps(sheet, time.Now()); len(gaps) != 2 || !gaps[0].At.Equal(slot(-2)) {
		t.Fatalf("after the run as of it: %+v", gaps)
	}

	if _, err := a.Dismiss(sheet, "2001-01-01T09:00", false, time.Now()); err == nil {
		t.Fatal("dismissed a gap it doesn't have")
	}
	got, err := a.Dismiss(sheet, slot(-2).Format("2006-01-02T15:04"), false, time.Now())
	if err != nil || len(got) != 1 {
		t.Fatalf("dismiss: %+v %v", got, err)
	}
	page, err := a.RunsPage(history.Filter{Routine: "timesheet"}, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range page.Runs {
		if r.Dismissed != (r.Occurrence == got[0].Occurrence) {
			t.Fatalf("dismissed marked wrong: %+v", r)
		}
	}
	if e, err := a.RunEntry(got[0].Run); err != nil || !e.Dismissed || e.Outcome != runstatus.OutcomeFailed {
		t.Fatalf("show: %+v %v", e, err)
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 1 || e.OldestGap.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("after dismissing: %+v", e)
	}
	if _, err := a.Dismiss(login, "", true, time.Now()); err == nil {
		t.Fatal("dismissed gaps of one whose runs supersede")
	}

	// Overridden in its settings: login's runs stand alone too.
	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: login.Settings()}).Set("routines.login.each-run", "stands-alone"); err != nil {
		t.Fatal(err)
	}
	if gaps, _ := a.Gaps(login, time.Now()); len(gaps) != 3 {
		t.Fatalf("overridden: %+v", gaps)
	}
	if got, err := a.Dismiss(login, "", true, time.Now()); err != nil || len(got) != 3 {
		t.Fatalf("dismiss all: %+v %v", got, err)
	}
	if gaps, _ := a.Gaps(login, time.Now()); len(gaps) != 0 {
		t.Fatalf("after dismissing all: %+v", gaps)
	}
	if runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "login"}); len(runs) != 5 {
		t.Fatalf("dismissing wrote runs: %+v", runs)
	}
}

// A hook whose runs stand alone records an event dropped as stale as
// missed, with the event: a gap of that event.
func TestStaleEventIsAGap(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	e := &events{reload: func() (*App, error) { return a, nil }}
	ev := watchers.Event{ID: "m1", Type: "meeting.started", Watcher: "cal", At: time.Now().Add(-time.Hour)}
	e.offer(context.Background(), listener{name: "notes", staleness: time.Minute}, ev, time.Now())
	gaps, err := a.Gaps(x, time.Now())
	if err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m1" || gaps[0].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
	rec, err := history.Get(a.Layout.History(), gaps[0].Run)
	if err != nil || len(rec.Events) != 1 || rec.Events[0].ID != "m1" {
		t.Fatalf("its event isn't kept: %+v %v", rec, err)
	}
	// Part of a batch gone stale waiting: only that part.
	fresh := watchers.Event{ID: "m2", Watcher: "cal", At: time.Now()}
	occ := EventOccurrence(trigger.Event, ev, fresh)
	kept, ok := keepFresh(occ, time.Minute, time.Now())
	if stale, dropped := staleOf(occ, kept, ok); !dropped || len(occurrenceEvents(stale)) != 1 || occurrenceEvents(stale)[0].ID != "m1" {
		t.Fatalf("stale part: %+v", stale)
	}
}

// An event its watcher prints again after forgetting it, once it's past
// staleness, isn't recorded as missed: it has a record already.
func TestReprintedEventDoesntReopen(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	ev := watchers.Event{ID: "m1", Type: "meeting.started", Watcher: "cal", At: time.Now().Add(-8 * 24 * time.Hour)}
	occ := EventOccurrence(trigger.Event, ev)
	recordRun(a, "notes", occ, runstatus.Run{StartedAt: ev.At, Outcome: runstatus.OutcomeSuccess}, nil)
	e := &events{reload: func() (*App, error) { return a, nil }}
	e.offer(context.Background(), listener{name: "notes", staleness: time.Minute}, ev, time.Now())
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "notes"})
	if len(runs) != 1 || entryOf(t, a, "notes").LastRun.Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("re-printed event recorded again: %+v", runs)
	}
}
