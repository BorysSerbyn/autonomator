package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func writeGapsRoutine(t testing.TB, a *App, name, front string) *Hook {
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

// turnOn records name as turned on at since with schedule, as the
// scheduler does.
func turnOn(t testing.TB, a *App, name, schedule string, since time.Time) {
	t.Helper()
	tick(t, a, scheduler.Job{Name: name, Schedule: schedule, Enabled: true, StandsAlone: true}, since)
}

// tick is the scheduler seeing j at now.
func tick(t testing.TB, a *App, j scheduler.Job, now time.Time) {
	t.Helper()
	j.Window = 14 * 24 * time.Hour
	d := &dispatch.Dispatcher{Run: func(context.Context, dispatch.Due) {}, Missed: func(dispatch.Due, time.Duration) {},
		Now: func() time.Time { return now }}
	s := &scheduler.Scheduler{
		StatePath:  a.Layout.SchedulerState(),
		Jobs:       func() ([]scheduler.Job, error) { return []scheduler.Job{j}, nil },
		Dispatcher: d,
		Now:        func() time.Time { return now },
	}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.Wait()
}

func entryOf(t *testing.T, a *App, name string) runstatus.Routine {
	t.Helper()
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	return s.Entry(name)
}

// A routine's occurrences while it was on that no run succeeded at are
// gaps when its runs stand alone, whatever happened (no run, a failure, a
// stop), and none when they supersede; a later success leaves them
// (yellow). A run as of an occurrence closes it, and so does dismissing
// it, one or all.
func TestGapsByEachRun(t *testing.T) {
	a := testApp(t)
	const sched = "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\n"
	sheet := writeGapsRoutine(t, a, "timesheet", sched+"autonomator.each-run: stands-alone\n")
	login := writeGapsRoutine(t, a, "login", sched)
	hour := time.Now().Truncate(time.Hour)
	due := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	for _, name := range []string{"timesheet", "login"} {
		turnOn(t, a, name, "0 * * * *", due(-4).Add(-time.Minute))
		recordRun(a, nil, name, occurrence.New(occurrence.Schedule, due(-20)), runstatus.Run{StartedAt: due(-20), Outcome: runstatus.OutcomeFailed}, nil)
		recordRun(a, nil, name, occurrence.New(occurrence.Schedule, due(-3)), runstatus.Run{StartedAt: due(-3), Outcome: runstatus.OutcomeFailed}, nil)
		recordRun(a, nil, name, occurrence.New(occurrence.Schedule, due(-2)), runstatus.Run{StartedAt: due(-2), Outcome: runstatus.OutcomeStopped}, nil)
		recordRun(a, nil, name, occurrence.New(occurrence.Schedule, due(-1)), runstatus.Run{StartedAt: due(-1), Outcome: runstatus.OutcomeSuccess}, nil)
	}
	if e := entryOf(t, a, "timesheet"); e.Gaps != 3 || !e.OldestGap.At.Equal(due(-4)) || e.OldestGap.Outcome != runstatus.OutcomeMissed ||
		e.OldestGap.Run != "" || e.Health != runstatus.HealthAttention {
		t.Fatalf("stands alone: %+v %+v", e, e.OldestGap)
	}
	if e := entryOf(t, a, "login"); e.Gaps != 0 || e.Health != runstatus.HealthOK {
		t.Fatalf("supersedes: %+v", e)
	}

	recordRun(a, nil, "timesheet", occurrence.New(occurrence.Backfill, due(-4)), runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, nil)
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
	if runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "login"}); len(runs) != 4 {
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
	turnOn(t, a, "notes", "", time.Now().Add(-2*time.Hour))
	e := &events{reload: func() (*App, error) { return a, nil }}
	ev := watchers.Event{ID: "m1", Type: "meeting.started", Watcher: "cal", At: time.Now().Add(-time.Hour)}
	e.offer(context.Background(), listener{t: hookTrigger(t, a, "notes"), staleness: time.Minute}, ev, time.Now())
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
	occ := hooks.Occurrence(occurrence.Event, ev, fresh)
	kept, stale := hooks.Split(occ, time.Minute, time.Now())
	if len(kept) != 1 || kept[0].ID != "m2" {
		t.Fatalf("fresh part: %+v", kept)
	}
	if len(stale) != 1 || stale[0].ID != "m1" {
		t.Fatalf("stale part: %+v", stale)
	}
}

// An event its watcher prints again after forgetting it, once it's past
// staleness, isn't recorded as missed: it has a record already.
func TestReprintedEventDoesntReopen(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	ev := watchers.Event{ID: "m1", Type: "meeting.started", Watcher: "cal", At: time.Now().Add(-8 * 24 * time.Hour)}
	occ := hooks.Occurrence(occurrence.Event, ev)
	recordRun(a, nil, "notes", occ, runstatus.Run{StartedAt: ev.At, Outcome: runstatus.OutcomeSuccess}, nil)
	e := &events{reload: func() (*App, error) { return a, nil }}
	e.offer(context.Background(), listener{t: hookTrigger(t, a, "notes"), staleness: time.Minute}, ev, time.Now())
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "notes"})
	if len(runs) != 1 || entryOf(t, a, "notes").LastRun.Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("re-printed event recorded again: %+v", runs)
	}
}

// The daemon works out gaps the first time, when the config or the time on
// changes and GapsRefresh after; otherwise it keeps those recorded.
func TestGapsWorkedOutWhenChanged(t *testing.T) {
	a := testApp(t)
	writeGapsRoutine(t, a, "hourly", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n")
	now := time.Now()
	turnOn(t, a, "hourly", "0 * * * *", now.Add(-5*time.Hour))
	checked := gapChecks{}
	keeps := func(at time.Time) bool {
		t.Helper()
		s := map[string]runstatus.Setup{"hourly": {}}
		all, _ := a.runnables()
		withGaps(a, &pass{all: all, setups: s, now: at}, checked)
		if !s["hourly"].KeepGaps && s["hourly"].Gaps == 0 {
			t.Fatalf("no gaps worked out: %+v", s["hourly"])
		}
		return s["hourly"].KeepGaps
	}
	if keeps(now) {
		t.Fatal("first time: kept")
	}
	if !keeps(now.Add(time.Minute)) {
		t.Fatal("nothing changed: worked out")
	}
	turnOn(t, a, "hourly", "30 * * * *", now.Add(-3*time.Hour))
	if keeps(now.Add(2 * time.Minute)) {
		t.Fatal("time on changed: kept")
	}
	if keeps(now.Add(2*time.Minute + GapsRefresh)) {
		t.Fatal("refresh due: kept")
	}
}

// Pausing a yellow routine and resuming it keeps its gaps: the paused
// stretch has no occurrences, and nothing starts afresh.
func TestPauseKeepsGaps(t *testing.T) {
	a := testApp(t)
	const hourly = "0 * * * *"
	x := writeGapsRoutine(t, a, "timesheet", "autonomator.schedule: \""+hourly+"\"\nautonomator.staleness: 30m\nautonomator.each-run: stands-alone\n")
	hour := time.Now().Truncate(time.Hour)
	due := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	gaps := func(now time.Time) []int {
		t.Helper()
		gs, err := a.Gaps(x, now)
		if err != nil {
			t.Fatal(err)
		}
		var hs []int
		for _, g := range gs {
			hs = append(hs, int(g.At.Sub(hour)/time.Hour))
		}
		return hs
	}
	turnOn(t, a, "timesheet", hourly, due(-10).Add(-time.Minute))
	recordRun(a, nil, "timesheet", occurrence.New(occurrence.Schedule, due(-7)), runstatus.Run{StartedAt: due(-7), Outcome: runstatus.OutcomeSuccess}, nil)
	if got := gaps(due(-6).Add(45 * time.Minute)); !slices.Equal(got, []int{-10, -9, -8, -6}) {
		t.Fatalf("before the pause: %v", got)
	}
	tick(t, a, scheduler.Job{Name: "timesheet", Schedule: hourly, StandsAlone: true}, due(-6).Add(50*time.Minute))
	turnOn(t, a, "timesheet", hourly, due(-3).Add(30*time.Minute))
	if got := gaps(due(-1).Add(45 * time.Minute)); !slices.Equal(got, []int{-10, -9, -8, -6, -2, -1}) {
		t.Fatalf("after the resume: %v", got)
	}
	syncGaps(a, x, nil)
	if e := entryOf(t, a, "timesheet"); e.Health != runstatus.HealthAttention || !e.OldestGap.At.Equal(due(-10)) {
		t.Fatalf("resumed: %+v %+v", e, e.OldestGap)
	}
}

// A hook's gaps are its events from when its runs came to stand alone:
// those that failed before aren't.
func TestHookGapsFromWhenItStandsAlone(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	failed := func(id string, at time.Time) {
		ev := watchers.Event{ID: id, Type: "meeting.started", Watcher: "cal", At: at}
		recordRun(a, nil, "notes", hooks.Occurrence(occurrence.Event, ev), runstatus.Run{StartedAt: at, Outcome: runstatus.OutcomeFailed}, nil)
	}
	now := time.Now()
	tick(t, a, scheduler.Job{Name: "notes", Enabled: true}, now.Add(-4*time.Hour))
	failed("m1", now.Add(-3*time.Hour))
	turnOn(t, a, "notes", "", now.Add(-2*time.Hour))
	failed("m2", now.Add(-time.Hour))
	if gaps, err := a.Gaps(x, now); err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m2" {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
}

func hookTrigger(t *testing.T, a *App, name string) *on {
	t.Helper()
	x, err := a.FindHook(name)
	if err != nil {
		t.Fatal(err)
	}
	return x.Trigger.(*on)
}
