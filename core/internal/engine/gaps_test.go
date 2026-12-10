package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func turnOn(t testing.TB, a *App, name, schedule string, since time.Time) {
	t.Helper()
	tick(t, a, job{Name: name, Schedule: schedule, Enabled: true, StandsAlone: true}, since)
}

func tick(t testing.TB, a *App, j job, now time.Time) {
	t.Helper()
	h := clock.Hook{Name: j.Name, Trigger: occurrence.Trigger{Schedule: occurrence.Schedule(j.Schedule)}, On: j.Enabled}
	if j.StandsAlone {
		h.Keep = 14 * 24 * time.Hour
	}
	c := &clock.Clock{StatePath: a.Layout.SchedulerState(), Disp: &dispatch.Dispatcher{Run: func(context.Context, dispatch.Due) {}, Missed: func(dispatch.Due, time.Duration) {}}}
	if err := c.Tick(context.Background(), []clock.Hook{h}, now); err != nil {
		t.Fatal(err)
	}
}

func entryOf(t *testing.T, a *App, name string) runstatus.Routine {
	t.Helper()
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	return s.Entry(name)
}

func TestGapsByEachRun(t *testing.T) {
	a := testApp(t)
	const sched = "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\n"
	sheet := writePrompt(t, a, "timesheet", sched+"autonomator.each-run: stands-alone\n")
	login := writePrompt(t, a, "login", sched)
	hour := time.Now().Truncate(time.Hour)
	due := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	for _, name := range []string{"timesheet", "login"} {
		turnOn(t, a, name, "0 * * * *", due(-4).Add(-time.Minute))
		record(a, occurrence.At(name, occurrence.OnEvent, due(-20)), runstatus.Run{StartedAt: due(-20), Outcome: runstatus.OutcomeFailed})
		record(a, occurrence.At(name, occurrence.OnEvent, due(-3)), runstatus.Run{StartedAt: due(-3), Outcome: runstatus.OutcomeFailed})
		record(a, occurrence.At(name, occurrence.OnEvent, due(-2)), runstatus.Run{StartedAt: due(-2), Outcome: runstatus.OutcomeStopped})
		record(a, occurrence.At(name, occurrence.OnEvent, due(-1)), runstatus.Run{StartedAt: due(-1), Outcome: runstatus.OutcomeSuccess})
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 3 || !e.OldestGap.At.Equal(due(-4)) || e.OldestGap.Outcome != runstatus.OutcomeMissed ||
		e.OldestGap.Run != "" || e.Health != runstatus.HealthAttention {
		t.Fatalf("stands alone: %+v %+v", e, e.OldestGap)
	}
	if e := entryOf(t, a, "login"); e.Gaps != 0 || e.Health != runstatus.HealthOK {
		t.Fatalf("supersedes: %+v", e)
	}

	record(a, occurrence.At("timesheet", occurrence.Backfill, due(-4)), runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	if gaps, _ := a.Gaps(sheet, time.Now()); len(gaps) != 2 || !gaps[0].At.Equal(due(-3)) {
		t.Fatalf("after the run as of it: %+v", gaps)
	}

	if _, err := a.Dismiss(sheet, "2001-01-01T09:00", false, time.Now()); err == nil {
		t.Fatal("dismissed a gap it doesn't have")
	}
	got, err := a.Dismiss(sheet, occurrence.Key(due(-3)), false, time.Now())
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
	if runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "login"}); len(runs) != 4 {
		t.Fatalf("dismissing wrote runs: %+v", runs)
	}
}

func TestStaleEventIsAGapOnce(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n")
	addHook(t, a, "notes", hooks.DescriptionFile, recordingHook+"each-run: stands-alone\nstaleness: 1m\n", "cat >> got.jsonl\n")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	turnOn(t, a, "notes", "", now.Add(-48*time.Hour))
	old := occurrence.Observed{ID: "m0", Type: "meeting.started", Stream: "cal", At: now.Add(-30 * time.Hour)}
	record(a, occurrence.Of("notes", occurrence.OnEvent, old), runstatus.Run{StartedAt: old.At, Outcome: runstatus.OutcomeSuccess})
	hear(listen(t, a), "cal", event("m1", "meeting.started", now.Add(-time.Hour)), old)
	gaps, err := a.Gaps(x, time.Now())
	if err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m1" || gaps[0].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
	rec, err := history.Get(a.Layout.History(), gaps[0].Run)
	if err != nil || len(rec.Events) != 1 || rec.Events[0].ID != "m1" {
		t.Fatalf("its event isn't kept: %+v %v", rec, err)
	}
	if runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "notes"}); len(runs) != 2 || len(gotEvents(a, "notes")) != 0 {
		t.Fatalf("an event with a record already was recorded again, or a stale one ran: %+v", runs)
	}
}

func TestHookGapsFromWhenItStandsAlone(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	failed := func(id string, at time.Time) {
		ev := occurrence.Observed{ID: id, Type: "meeting.started", Stream: "cal", At: at}
		record(a, occurrence.Of("notes", occurrence.OnEvent, ev), runstatus.Run{StartedAt: at, Outcome: runstatus.OutcomeFailed})
	}
	now := time.Now()
	tick(t, a, job{Name: "notes", Enabled: true}, now.Add(-4*time.Hour))
	failed("m1", now.Add(-3*time.Hour))
	turnOn(t, a, "notes", "", now.Add(-2*time.Hour))
	failed("m2", now.Add(-time.Hour))
	if gaps, err := a.Gaps(x, now); err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m2" {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
}
