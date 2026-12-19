//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func hourlyGaps(t *testing.T, a *App, name string, n int) []string {
	t.Helper()
	hour := time.Now().Truncate(time.Hour)
	on := occurrence.Listening{Schedule: "0 * * * *", Since: hour.Add(-time.Duration(n)*time.Hour - time.Minute)}
	turnOn(t, a, name, string(on.Schedule), on.Since)
	readGapsAt(t, a, time.Now())
	var occ []string
	for o := range on.Replay("x", hour.Add(-time.Nanosecond)) {
		occ = append(occ, o.Key())
	}
	slices.Reverse(occ)
	return occ
}

func catchUpHere(ctx context.Context, a *App, x *Automation, run func(ctx context.Context, occ occurrence.Actual) error) (CaughtUp, error) {
	n, err := a.graph.automationNamed(x.Name())
	if err != nil {
		return CaughtUp{}, err
	}
	return n.caughtUp(ctx, a, func(ctx context.Context, g runstatus.Gap) error {
		occ, err := x.trigger.recall(a, x.Name(), g)
		if err != nil {
			return err
		}
		return run(ctx, occ)
	}), nil
}

func runHere(a *App, x *Automation) func(ctx context.Context, occ occurrence.Actual) error {
	return func(ctx context.Context, occ occurrence.Actual) error {
		_, err := a.Run(ctx, x, RunOptions{Occurrence: occ})
		return err
	}
}

func notificationsOf(t *testing.T, a *App) []notifications.Notification {
	t.Helper()
	f, err := a.Notifications()
	if err != nil {
		t.Fatal(err)
	}
	return f.Notifications
}

func TestCatchUpOnEventsReplaysAndStaysGreen(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "notes", "routine.yaml", recordingHook+"each-run: stands-alone\n",
		"read ev; echo \"$ev\" >> got.jsonl; case \"$ev\" in *m2*) exit 1;; esac\n")
	x, err := a.Runnable("notes")
	if err != nil {
		t.Fatal(err)
	}
	turnOn(t, a, "notes", "", time.Now().Add(-2*time.Hour))
	for _, id := range []string{"m1", "m2", "m3"} {
		ev := occurrence.Observed{ID: id, Type: "meeting.started", Stream: "cal", At: time.Now().Add(-time.Hour), Data: map[string]any{"title": id}}
		outcome := runstatus.OutcomeFailed
		if id == "m3" {
			outcome = runstatus.OutcomeSuccess
		}
		record(a, occurrence.Of("notes", occurrence.OnEvent, ev), runstatus.Run{StartedAt: time.Now(), Outcome: outcome})
	}
	readRunsNow(t, a)
	if e := entryOf(t, a, "notes"); e.Gaps != 2 || e.Health != runstatus.HealthError || e.Summary != "the stream cal isn't installed" {
		t.Fatalf("before: %+v", e)
	}
	told := len(notificationsOf(t, a))
	was := turnPoll
	turnPoll = time.Millisecond
	t.Cleanup(func() { turnPoll = was })
	res, err := catchUpHere(context.Background(), a, x, runHere(a, x))
	if err != nil || res.Done != 1 || res.Failed != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := gotEvents(a, "notes"); !slices.Equal(got, []string{"m1", "m2"}) {
		t.Fatalf("replayed %v", got)
	}
	gaps, _ := a.Gaps(x, time.Now())
	if len(gaps) != 1 || gaps[0].Occurrence != "cal:m2" {
		t.Fatalf("gaps after: %+v", gaps)
	}
	rec, _ := history.Get(a.Layout.History(), gaps[0].Run)
	if rec.Origin != occurrence.CatchUp || len(rec.Events) != 1 || rec.Events[0].Data["title"] != "m2" {
		t.Fatalf("its catch-up record: %+v", rec)
	}
	e := entryOf(t, a, "notes")
	if e.LastRun.Outcome != runstatus.OutcomeSuccess || e.Gaps != 1 {
		t.Fatalf("after: %+v", e)
	}
	for _, n := range notificationsOf(t, a)[told:] {
		if n.Source == notifications.SourceSystem && !n.Gaps {
			t.Fatalf("a failed catch-up notified: %+v", n)
		}
	}
}

func TestBackfill(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9,17 * * *\"\nautonomator.each-run: stands-alone\n")
	now := time.Now()
	turnOn(t, a, "sheet", "0 9,17 * * *", now)
	readGapsAt(t, a, now)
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
	record(a, occurrence.At("sheet", occurrence.Backfill, day.Add(9*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeSuccess})
	record(a, occurrence.At("sheet", occurrence.Backfill, day.Add(17*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeFailed})
	take, left, err := a.CatchUpPlan(x, made, now)
	if err != nil || left != 0 || len(take) != 4 || !take[0].At.Equal(day.Add(-3*time.Hour)) || take[1].Outcome != runstatus.OutcomeFailed || take[2].Run != "" || take[2].Outcome != "" || take[2].Origin != occurrence.Backfill ||
		!take[3].At.Equal(day.AddDate(0, 0, 1).Add(17*time.Hour)) {
		t.Fatalf("plan: %+v %d %v", take, left, err)
	}
	if gaps, _ := a.Gaps(x, now); len(gaps) != 0 {
		t.Fatalf("a dry run made them: %+v", gaps)
	}
	if err := a.CheckCatchUp(x); err != nil {
		t.Fatal(err)
	}
	if err := a.requestCatchUp("sheet", made); err != nil {
		t.Fatal(err)
	}
	if gaps, _ := a.Gaps(x, now); len(gaps) != 4 {
		t.Fatalf("backfilled: %+v", gaps)
	}
	n, err := a.graph.automationNamed("sheet")
	if err != nil {
		t.Fatal(err)
	}
	if kept := n.marked().Backfilled; len(kept) != 4 {
		t.Fatalf("kept %v", kept)
	}
	login := writePrompt(t, a, "login", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.CheckCatchUp(login); err == nil {
		t.Fatal("caught up one whose runs supersede")
	}
	month, _ := ParseBackfill(now.AddDate(0, 0, -30).Format("2006-01-02"), "", nil, now)
	every := writePrompt(t, a, "every", "autonomator.schedule: \"* * * * *\"\n")
	if _, err := a.BackfillOccurrences(every, month, now); err == nil {
		t.Fatal("backfilled more than 1000 occurrences")
	}
	if _, err := ParseBackfill("", "", []string{now.Add(time.Hour).Format("2006-01-02T15:04")}, now); err == nil {
		t.Fatal("a day after today")
	}
}

func TestCatchUpTakesThe20Oldest(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "timesheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n")
	occ := hourlyGaps(t, a, "timesheet", 23)
	if take, left, err := a.CatchUpPlan(x, nil, time.Now()); err != nil || len(take) != 20 || left != 3 || take[0].Occurrence != occ[0] {
		t.Fatalf("plan: %d %d %v", len(take), left, err)
	}
	recordRan(t, a, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	calls := 0
	ctx, stop := context.WithCancelCause(context.Background())
	res, err := catchUpHere(ctx, a, x, func(ctx context.Context, o occurrence.Actual) error {
		calls++
		if entryOf(t, a, "timesheet").CatchingUp == nil {
			t.Error("run status doesn't show the catch-up")
		}
		if o.Key() == occ[1] {
			stop(ErrStopped)
		}
		return context.Cause(ctx)
	})
	if err != nil || !res.Stopped || res.Done != 1 || res.Left != 19 || calls != 2 {
		t.Fatalf("result %+v after %d runs: %v", res, calls, err)
	}
	if ns := notificationsOf(t, a); len(ns) != 1 || ns[0].Title != "timesheet: Stopped: caught up 1 of 20, 19 not run" {
		t.Fatalf("notifications: %+v", ns)
	}
	if gaps, _ := a.Gaps(x, time.Now()); len(gaps) != 23 {
		t.Fatalf("the stopped and unrun aren't gaps: %d", len(gaps))
	}

	var ran []string
	res, err = catchUpHere(context.Background(), a, x, func(_ context.Context, o occurrence.Actual) error {
		if o.Origin() != occurrence.CatchUp {
			t.Errorf("not a catch-up as of its time: %+v", o)
		}
		ran = append(ran, o.Key())
		if len(ran)%3 == 0 {
			return errors.New("failed")
		}
		return nil
	})
	if err != nil || !slices.Equal(ran, occ[:20]) {
		t.Fatalf("ran %v, want the oldest 20: %v", ran, err)
	}
	if res.Taken != 20 || res.Done+res.Failed != 20 || res.Failed == 0 || res.Left != 0 || res.Stopped {
		t.Fatalf("result: %+v", res)
	}
	ns := notificationsOf(t, a)
	if n := ns[len(ns)-1]; len(ns) != 2 || !n.Gaps || n.Hook != "timesheet" || n.Source != notifications.SourceSystem || n.Title != "timesheet: Caught up 14 of 20; 6 failed" {
		t.Fatalf("notifications: %+v", ns)
	}
	if e := entryOf(t, a, "timesheet"); e.CatchingUp != nil {
		t.Fatalf("still catching up: %+v", e.CatchingUp)
	}
}

func TestWhatHappensWhileHistoryIsReadIsKept(t *testing.T) {
	a := testApp(t)
	sheet := writePrompt(t, a, "timesheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n")
	hour := time.Now().Truncate(time.Hour)
	at := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	turnOn(t, a, "timesheet", "0 * * * *", at(-5).Add(-time.Minute))
	record(a, occurrence.At("timesheet", occurrence.OnEvent, at(-4)), runstatus.Run{StartedAt: at(-4), Outcome: runstatus.OutcomeFailed})
	held := a.Layout.SchedulerState()
	raw, err := os.ReadFile(held)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(held); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(held, 0o600); err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1)
	go func() { read <- a.findGaps(sheet, true, at(-2).Add(30*time.Minute)) }()
	w, err := os.OpenFile(held, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.change(&cameDue{Name: "timesheet", At: []time.Time{at(-1), at(0)}}); err != nil {
		t.Fatal(err)
	}
	record(a, occurrence.At("timesheet", occurrence.OnEvent, at(-3)), runstatus.Run{StartedAt: at(-3), Outcome: runstatus.OutcomeSuccess})
	if err := a.change(&dismissedGaps{Name: "timesheet", Occurrences: []string{occurrence.Key(at(-5))}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	gaps, err := a.Gaps(sheet, time.Now())
	var got []string
	for _, g := range gaps {
		got = append(got, g.At.Format("15")+"/"+string(g.Outcome))
	}
	if want := []string{at(-4).Format("15") + "/failed", at(-2).Format("15") + "/missed", at(-1).Format("15") + "/missed"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v (%v)", got, want, err)
	}
}

func TestTheDaemonCatchesUpUntilStopped(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "sleep 30\n")
	hourlyGaps(t, a, "sheet", 3)
	startDaemon(t, a, "sheet")
	ctx := context.Background()
	if err := a.StartCatchUp(ctx, "sheet", nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "it catches up", func() bool { h := statusHook(a, "sheet"); return h != nil && h.CatchingUp != nil })
	if err := a.StartCatchUp(ctx, "sheet", nil); err == nil {
		t.Fatal("a second catch-up started while one runs")
	}
	stopped, err := a.Stop(ctx, "sheet")
	if err != nil || stopped.Outcome != runstatus.OutcomeStopped || stopped.Reason != "its catch-up stopped; the gaps it didn't run stay gaps" {
		t.Fatalf("stopped: %+v %v", stopped, err)
	}
	waitUntil(t, "the catch-up ended", func() bool { h := statusHook(a, "sheet"); return h != nil && h.CatchingUp == nil })
	if ns := notificationsOf(t, a); len(ns) != 1 || ns[0].Title != "sheet: Stopped: caught up 0 of 3, 3 not run" {
		t.Fatalf("notifications: %+v", ns)
	}
}
