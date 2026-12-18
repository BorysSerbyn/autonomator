package engine

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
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

func entryOf(t *testing.T, a *App, name string) runstatus.Entry {
	t.Helper()
	return judgedStatus(t, a, time.Now()).Entry(name)
}

func TestGapsByEachRun(t *testing.T) {
	a := testApp(t)
	const sched = "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.outcome: {done: It went., nothingToDo: []}\n"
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
	readRunsNow(t, a)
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
	page, err := a.RunsPage(history.Filter{Hook: "timesheet"}, "")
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
	a.Reread()
	readRunsNow(t, a)
	if gaps, _ := a.Gaps(login, time.Now()); len(gaps) != 3 {
		t.Fatalf("overridden: %+v", gaps)
	}
	if got, err := a.Dismiss(login, "", true, time.Now()); err != nil || len(got) != 3 {
		t.Fatalf("dismiss all: %+v %v", got, err)
	}
	if gaps, _ := a.Gaps(login, time.Now()); len(gaps) != 0 {
		t.Fatalf("after dismissing all: %+v", gaps)
	}
	if runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "login"}); len(runs) != 4 {
		t.Fatalf("dismissing wrote runs: %+v", runs)
	}
}

func TestGapsOnceReadFollowWhatHappensWithoutTheDisk(t *testing.T) {
	a := testApp(t)
	sheet := writePrompt(t, a, "timesheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n")
	hour := time.Now().Truncate(time.Hour)
	turnOn(t, a, "timesheet", "0 * * * *", hour.Add(-3*time.Hour-time.Minute))
	record(a, occurrence.At("timesheet", occurrence.OnEvent, hour.Add(-3*time.Hour)), runstatus.Run{StartedAt: hour.Add(-3 * time.Hour), Outcome: runstatus.OutcomeFailed})
	readRunsNow(t, a)
	if err := os.RemoveAll(a.Layout.History()); err != nil {
		t.Fatal(err)
	}
	if err := a.change(&cameDue{Name: "timesheet", At: []time.Time{hour.Add(-2 * time.Hour), hour.Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	record(a, occurrence.At("timesheet", occurrence.OnEvent, hour.Add(-2*time.Hour)), runstatus.Run{StartedAt: hour.Add(-2 * time.Hour), Outcome: runstatus.OutcomeSuccess})
	gaps, err := a.Gaps(sheet, time.Now())
	if err != nil || len(gaps) != 2 || gaps[0].Outcome != runstatus.OutcomeFailed || !gaps[1].At.Equal(hour.Add(-time.Hour)) || gaps[1].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("%+v %v", gaps, err)
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 2 {
		t.Fatalf("status: %+v", e)
	}
}
