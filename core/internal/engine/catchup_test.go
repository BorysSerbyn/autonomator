//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/trigger"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// hourlyGaps turns name (an hourly routine) on just before its slot n
// hours ago, so the slots since, before this hour's, are its gaps, and
// returns their occurrences, the oldest first.
func hourlyGaps(t *testing.T, a *App, name string, n int) []string {
	t.Helper()
	hour := time.Now().Truncate(time.Hour)
	turnOn(t, a, name, "0 * * * *", hour.Add(-time.Duration(n)*time.Hour-time.Minute))
	var occ []string
	for i := n; i > 0; i-- {
		occ = append(occ, history.OccurrenceAt(hour.Add(-time.Duration(i)*time.Hour)))
	}
	return occ
}

// fakeCatchUpRun replaces a catch-up's runs for a test.
func fakeCatchUpRun(t *testing.T, run func(ctx context.Context, o RunOptions) error) {
	t.Helper()
	was := catchUpRun
	catchUpRun = func(ctx context.Context, _ *App, _ Runnable, o RunOptions) error { return run(ctx, o) }
	t.Cleanup(func() { catchUpRun = was })
}

func notificationsOf(t *testing.T, a *App) []notifications.Notification {
	t.Helper()
	f, err := notifications.Load(a.Layout.Notifications())
	if err != nil {
		t.Fatal(err)
	}
	return f.Notifications
}

// One catch-up takes the 20 oldest gaps, as of their times, in batches of
// 5 started together, each batch once the one before has ended; a failure
// doesn't stop the rest, and one notification ends it.
func TestCatchUpTakes20InBatchesOf5(t *testing.T) {
	a := testApp(t)
	x := writeGapsRoutine(t, a, "timesheet", "automator.schedule: \"0 * * * *\"\nautomator.each-run: stands-alone\n")
	occ := hourlyGaps(t, a, "timesheet", 23)
	if take, left, err := a.CatchUpPlan(x, nil, time.Now()); err != nil || len(take) != 20 || left != 3 || take[0].Occurrence != occ[0] {
		t.Fatalf("plan: %d %d %v", len(take), left, err)
	}

	var mu sync.Mutex
	var ran []string
	arrived := 0
	gates := map[int]chan struct{}{}
	gate := func(batch int) chan struct{} {
		if gates[batch] == nil {
			gates[batch] = make(chan struct{})
		}
		return gates[batch]
	}
	fakeCatchUpRun(t, func(_ context.Context, o RunOptions) error {
		mu.Lock()
		if !o.CatchUp || o.Occurrence.Trigger != trigger.Backfill {
			t.Errorf("not a catch-up as of its time: %+v", o)
		}
		ran = append(ran, history.OccurrenceAt(o.Occurrence.At))
		fail := len(ran)%3 == 0
		batch := arrived / CatchUpBatch
		arrived++
		g := gate(batch)
		if arrived%CatchUpBatch == 0 {
			close(g) // the whole batch is running together
		}
		mu.Unlock()
		select {
		case <-g:
		case <-time.After(5 * time.Second):
			return errors.New("its batch never ran together")
		}
		if fail {
			return errors.New("failed again")
		}
		return nil
	})
	res, err := a.CatchUp(context.Background(), x, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ran)
	if !slices.Equal(ran, occ[:20]) {
		t.Fatalf("ran %v, want the oldest 20", ran)
	}
	if res.Taken != 20 || res.Done+res.Failed != 20 || res.Failed == 0 || res.Left != 0 || res.Stopped {
		t.Fatalf("result: %+v", res)
	}
	ns := notificationsOf(t, a)
	if len(ns) != 1 || !ns[0].Gaps || ns[0].Routine != "timesheet" || ns[0].Kind != notifications.KindApp ||
		!strings.Contains(ns[0].Title, "Caught up") || !strings.Contains(ns[0].Title, "failed again") {
		t.Fatalf("notifications: %+v", ns)
	}
	if e := entryOf(t, a, "timesheet"); e.CatchingUp != nil || a.CatchingUp("timesheet") {
		t.Fatalf("still catching up: %+v", e.CatchingUp)
	}
}

// Its own stop request ends a catch-up's runs and runs no more; what it
// didn't run, and the run it stopped, stay gaps. A stop request for the
// routine's other runs is left to them.
func TestCatchUpStop(t *testing.T) {
	was := stopPoll
	stopPoll = time.Millisecond
	t.Cleanup(func() { stopPoll = was })
	a := testApp(t)
	x := writeGapsRoutine(t, a, "timesheet", "automator.schedule: \"0 * * * *\"\nautomator.each-run: stands-alone\n")
	occ := hourlyGaps(t, a, "timesheet", 7)
	if err := runstatus.Record(a.Layout.RunStatus(), "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.RequestStop("timesheet", false); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	calls := 0
	fakeCatchUpRun(t, func(ctx context.Context, o RunOptions) error {
		mu.Lock()
		calls++
		if a.CatchingUp("timesheet") != true || entryOf(t, a, "timesheet").CatchingUp == nil {
			t.Error("run status doesn't show the catch-up")
		}
		mu.Unlock()
		switch history.OccurrenceAt(o.Occurrence.At) {
		case occ[0]:
			return nil
		case occ[1]:
			if err := a.RequestStop("timesheet", true); err != nil {
				t.Error(err)
			}
		}
		<-ctx.Done()
		return context.Cause(ctx)
	})
	res, err := a.CatchUp(context.Background(), x, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Stopped || res.Done != 1 || res.Left != 6 || calls != CatchUpBatch {
		t.Fatalf("result %+v after %d runs", res, calls)
	}
	if gaps, _ := a.Gaps(x, time.Now()); len(gaps) != 7 {
		t.Fatalf("the stopped and unrun aren't gaps: %d", len(gaps))
	}
	if a.CatchingUp("timesheet") || entryOf(t, a, "timesheet").CatchingUp != nil {
		t.Fatal("still catching up")
	}
	if _, err := os.Stat(a.Layout.StopRequest("timesheet")); err != nil {
		t.Fatalf("the catch-up took the routine's stop request: %v", err)
	}
}

// A catch-up's run leaves the routine's stop request alone, even one made
// while it ran: it's for the routine's other runs.
func TestCatchUpRunLeavesTheRoutinesStop(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", "hook.yaml", recordingHook+"each-run: stands-alone\n", "cat >/dev/null")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RequestStop("notes", false); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(a.Layout.StopRequest("notes"), later, later); err != nil {
		t.Fatal(err)
	}
	ev := watchers.Event{ID: "m1", Watcher: "cal", At: time.Now()}
	if _, err := a.Run(context.Background(), x, RunOptions{Occurrence: EventOccurrence(trigger.Event, ev), CatchUp: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Layout.StopRequest("notes")); err != nil {
		t.Fatalf("the catch-up's run took it: %v", err)
	}
}

// A hook's gaps run again with their events as kept; one that fails again
// stays a gap, and doesn't turn it red: its catch-up runs aren't its last.
func TestCatchUpHookReplaysAndStaysGreen(t *testing.T) {
	a := testApp(t)
	addHook(t, a, "notes", hooks.DescriptionFile, recordingHook+"each-run: stands-alone\n",
		"read ev; echo \"$ev\" >> got.jsonl; case \"$ev\" in *m2*) exit 1;; esac\n")
	x, err := a.FindHook("notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m1", "m2", "m3"} {
		ev := watchers.Event{ID: id, Type: "meeting.started", Watcher: "cal", At: time.Now().Add(-time.Hour), Data: map[string]any{"title": id}}
		outcome := runstatus.OutcomeFailed
		if id == "m3" {
			outcome = runstatus.OutcomeSuccess
		}
		recordRun(a, "notes", EventOccurrence(trigger.Event, ev), runstatus.Run{StartedAt: time.Now(), Outcome: outcome}, nil)
	}
	if e := entryOf(t, a, "notes"); e.Gaps != 2 || e.Health != runstatus.HealthAttention {
		t.Fatalf("before: %+v", e)
	}
	was := turnPoll
	turnPoll = time.Millisecond // its runs take turns
	t.Cleanup(func() { turnPoll = was })
	res, err := a.CatchUp(context.Background(), x, nil)
	if err != nil || res.Done != 1 || res.Failed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := gotEvents(a, "notes"); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"m1", "m2"}) {
		t.Fatalf("replayed %v", got)
	}
	gaps, _ := a.Gaps(x, time.Now())
	if len(gaps) != 1 || gaps[0].Occurrence != "cal:m2" {
		t.Fatalf("gaps after: %+v", gaps)
	}
	rec, _ := history.Get(a.Layout.History(), gaps[0].Run)
	if rec.Trigger != trigger.Event || len(rec.Events) != 1 || rec.Events[0].Data["title"] != "m2" {
		t.Fatalf("its catch-up record: %+v", rec)
	}
	e := entryOf(t, a, "notes")
	if e.LastRun.Outcome != runstatus.OutcomeSuccess || e.Health != runstatus.HealthAttention || e.Gaps != 1 {
		t.Fatalf("after: %+v", e)
	}
	for _, n := range notificationsOf(t, a) {
		if n.Kind == notifications.KindFailure {
			t.Fatalf("a failed catch-up notified: %+v", n)
		}
	}
}

// A catch-up starting while its lock is held for an instant (CatchingUp
// looking) waits for it instead of giving up.
func TestCatchUpWaitsForItsLock(t *testing.T) {
	a := testApp(t)
	x := writeGapsRoutine(t, a, "timesheet", "automator.each-run: stands-alone\n")
	unlock, err := filelock.Lock(a.Layout.CatchUpLock("timesheet"), false)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(10*time.Millisecond, unlock)
	if _, err := a.CatchUp(context.Background(), x, nil); err != nil {
		t.Fatal(err)
	}
}

// A backfill makes its schedule's slots on the days given and the times
// given, off its schedule too, occurrences: those no success closed and
// not dismissed are gaps, oldest first, kept until they're closed. It's
// refused when runs supersede, and for the future or past 1000.
func TestBackfill(t *testing.T) {
	a := testApp(t)
	x := writeGapsRoutine(t, a, "sheet", "automator.schedule: \"0 9,17 * * *\"\nautomator.each-run: stands-alone\n")
	now := time.Now()
	turnOn(t, a, "sheet", "0 9,17 * * *", now)
	d := now.AddDate(0, 0, -3)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
	days, err := ParseBackfill(day.Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02"), []string{day.Add(-3 * time.Hour).Format("2006-01-02T15:04")}, now)
	if err != nil {
		t.Fatal(err)
	}
	made, err := a.BackfillOccurrences(x, days, now)
	if err != nil || len(made) != 5 {
		t.Fatalf("made %v %v", made, err)
	}
	recordRun(a, "sheet", trigger.New(trigger.Backfill, day.Add(9*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeSuccess}, nil)
	recordRun(a, "sheet", trigger.New(trigger.Backfill, day.Add(17*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeFailed}, nil)
	take, left, err := a.CatchUpPlan(x, made, now)
	if err != nil || left != 0 || len(take) != 4 || !take[0].At.Equal(day.Add(-3*time.Hour)) || take[1].Outcome != runstatus.OutcomeFailed || take[2].Run != "" ||
		!take[3].At.Equal(day.AddDate(0, 0, 1).Add(17*time.Hour)) {
		t.Fatalf("plan: %+v %d %v", take, left, err)
	}
	if gaps, _ := a.Gaps(x, now); len(gaps) != 0 {
		t.Fatalf("a dry run made them: %+v", gaps)
	}
	if err := a.AddBackfilled(x, made); err != nil {
		t.Fatal(err)
	}
	if gaps, _ := a.Gaps(x, now); len(gaps) != 4 {
		t.Fatalf("backfilled: %+v", gaps)
	}
	if err := a.settleBackfilled("sheet"); err != nil {
		t.Fatal(err)
	}
	if kept, _ := history.Backfilled(a.Layout.Backfilled("sheet")); len(kept) != 4 {
		t.Fatalf("kept %v", kept)
	}
	if err := a.CheckCatchUp(x); err != nil {
		t.Fatal(err)
	}
	login := writeGapsRoutine(t, a, "login", "automator.schedule: \"0 9 * * *\"\n")
	if err := a.CheckCatchUp(login); err == nil {
		t.Fatal("caught up one whose runs supersede")
	}
	month, _ := ParseBackfill(now.AddDate(0, 0, -30).Format("2006-01-02"), "", nil, now)
	every := writeGapsRoutine(t, a, "every", "automator.schedule: \"* * * * *\"\n")
	if _, err := a.BackfillOccurrences(every, month, now); err == nil {
		t.Fatal("backfilled more than 1000 occurrences")
	}
	if _, err := ParseBackfill("", "", []string{now.Add(time.Hour).Format("2006-01-02T15:04")}, now); err == nil {
		t.Fatal("a day after today")
	}
}
