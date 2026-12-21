package engine

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func turnOn(t testing.TB, a *App, name, schedule string, since time.Time) {
	t.Helper()
	on := job{Name: name, Schedule: schedule, Enabled: true, StandsAlone: true}
	if a.graph.clock().ticked().Ticked == nil {
		off := on
		off.Enabled = false
		tick(t, a, off, since)
	}
	tick(t, a, on, since)
}

func tick(t testing.TB, a *App, j job, now time.Time) {
	t.Helper()
	h := clock.Hook{Name: j.Name, Trigger: occurrence.Trigger{Schedule: occurrence.Schedule(j.Schedule)}, On: j.Enabled}
	if rd, err := a.graph.assess(j.Name); err == nil {
		h.Trigger.Staleness = rd.Config.Staleness
	}
	if j.StandsAlone {
		h.Keep = 14 * 24 * time.Hour
	}
	for _, m := range a.graph.tick([]clock.Hook{h}, now).Missed {
		recordMissed(a, m.Due.Occurrence, runstatus.Run{StartedAt: m.Due.Occurrence.At(), Outcome: runstatus.OutcomeMissed, Reason: "not run"})
	}
}

func entryOf(t *testing.T, a *App, name string) runstatus.Entry {
	t.Helper()
	return judgedStatus(t, a, time.Now()).Row(name)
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
		tick(t, a, job{Name: name, Schedule: "0 * * * *", Enabled: true, StandsAlone: name == "timesheet"}, time.Now())
		recordRun(a, occurrence.At(name, occurrence.OnEvent, due(-3)), runstatus.Run{StartedAt: due(-3), Outcome: runstatus.OutcomeFailed})
		recordRun(a, occurrence.At(name, occurrence.OnEvent, due(-2)), runstatus.Run{StartedAt: due(-2), Outcome: runstatus.OutcomeStopped})
		recordRun(a, occurrence.At(name, occurrence.OnEvent, due(-1)), runstatus.Run{StartedAt: due(-1), Outcome: runstatus.OutcomeSuccess})
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 3 || !e.OldestGap.At.Equal(due(-4)) || e.OldestGap.Outcome != runstatus.OutcomeMissed ||
		e.OldestGap.Run != "" || e.Health != runstatus.HealthAttention {
		t.Fatalf("stands alone: %+v %+v", e, e.OldestGap)
	}
	recordRan(t, a, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning})
	s := judgedStatus(t, a, time.Now())
	if e, n := s.Row("timesheet"), published(s.Status(runstatus.DetailAll), "automation:timesheet"); !e.Running || e.Gaps != 3 || e.Health != runstatus.HealthAttention || n.Status.Health != e.Health {
		t.Fatalf("running with gaps, its row isn't its node's colour: %+v, %+v", e, n.Status)
	}
	if e := entryOf(t, a, "login"); e.Gaps != 0 || e.Health != runstatus.HealthOK {
		t.Fatalf("supersedes: %+v", e)
	}

	recordRun(a, occurrence.At("timesheet", occurrence.Backfill, due(-4)), runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	if gaps, _ := a.Gaps(sheet.Name(), time.Now()); len(gaps) != 2 || !gaps[0].At.Equal(due(-3)) {
		t.Fatalf("after the run as of it: %+v", gaps)
	}

	if _, err := a.Dismiss(sheet.Name(), "2001-01-01T09:00", false, time.Now()); err == nil {
		t.Fatal("dismissed a gap it doesn't have")
	}
	got, err := a.Dismiss(sheet.Name(), occurrence.Key(due(-3)), false, time.Now())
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
	if _, err := a.Dismiss(login.Name(), "", true, time.Now()); err == nil {
		t.Fatal("dismissed gaps of one whose runs supersede")
	}

	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: login.Settings()}).Set("routines.login.each-run", "stands-alone"); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	told(t, a)
	recordRun(a, occurrence.At("login", occurrence.OnEvent, due(0)), runstatus.Run{StartedAt: due(0), Outcome: runstatus.OutcomeFailed})
	if gaps, _ := a.Gaps(login.Name(), time.Now()); len(gaps) != 1 {
		t.Fatalf("overridden, gaps start then: %+v", gaps)
	}
	if got, err := a.Dismiss(login.Name(), "", true, time.Now()); err != nil || len(got) != 1 {
		t.Fatalf("dismiss all: %+v %v", got, err)
	}
	if gaps, _ := a.Gaps(login.Name(), time.Now()); len(gaps) != 0 {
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
	recordRun(a, occurrence.At("timesheet", occurrence.OnEvent, hour.Add(-3*time.Hour)), runstatus.Run{StartedAt: hour.Add(-3 * time.Hour), Outcome: runstatus.OutcomeFailed})
	if err := os.RemoveAll(a.Layout.History()); err != nil {
		t.Fatal(err)
	}
	if err := a.change(&gapsCameDue{Name: "timesheet", At: []time.Time{hour.Add(-2 * time.Hour), hour.Add(-time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	recordRun(a, occurrence.At("timesheet", occurrence.OnEvent, hour.Add(-2*time.Hour)), runstatus.Run{StartedAt: hour.Add(-2 * time.Hour), Outcome: runstatus.OutcomeSuccess})
	gaps, err := a.Gaps(sheet.Name(), time.Now())
	if err != nil || len(gaps) != 2 || gaps[0].Outcome != runstatus.OutcomeFailed || !gaps[1].At.Equal(hour.Add(-time.Hour)) || gaps[1].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("%+v %v", gaps, err)
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 2 {
		t.Fatalf("status: %+v", e)
	}
}

func TestGapsOpenAsTheClockPassesTheirTimesCloseAsTheyRunAndAreKept(t *testing.T) {
	a := testApp(t)
	sheet := writePrompt(t, a, "timesheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\nautonomator.staleness: 10m\n")
	hour := time.Now().Truncate(time.Hour)
	due := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	turnOn(t, a, "timesheet", "0 * * * *", time.Now())
	turnOn(t, a, "timesheet", "0 * * * *", due(4).Add(30*time.Minute))
	recordRun(a, occurrence.At("timesheet", occurrence.OnEvent, due(2)), runstatus.Run{StartedAt: due(2), Outcome: runstatus.OutcomeSuccess})
	recordRun(a, occurrence.At("timesheet", occurrence.OnEvent, due(3)), runstatus.Run{StartedAt: due(3), Outcome: runstatus.OutcomeFailed})
	var got []string
	for _, g := range ok(a.reloaded(t).Gaps(sheet.Name(), due(4).Add(30*time.Minute)))(t) {
		got = append(got, g.At.Format("15")+"/"+string(g.Outcome))
	}
	if want := []string{due(1).Format("15") + "/missed", due(3).Format("15") + "/failed", due(4).Format("15") + "/missed"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
