//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func hourlyGaps(t *testing.T, a *App, name string, n int) []string {
	t.Helper()
	hour := time.Now().Truncate(time.Hour)
	since := hour.Add(-time.Duration(n)*time.Hour - time.Minute)
	ticked(t, a, name, since)
	ticked(t, a, name, hour.Add(time.Second))
	recordRun(a, occurrence.At(name, occurrence.OnEvent, hour), runstatus.Run{StartedAt: hour, FinishedAt: &hour, Outcome: runstatus.OutcomeSuccess})
	var occ []string
	for at := range occurrence.Schedule("0 * * * *").Back(since, hour.Add(-time.Nanosecond)) {
		occ = append(occ, occurrence.Key(at))
	}
	slices.Reverse(occ)
	return occ
}

func caughtUpBy(t *testing.T, a *App, name string) (told string) {
	t.Helper()
	startDaemon(t, a, name)
	if err := NewClient(a.Layout).StartCatchUp(context.Background(), name, nil); err != nil {
		t.Fatal(err)
	}
	ran, since := -1, time.Now()
	for time.Since(since) < 10*time.Second {
		for _, n := range notificationsOf(t, a) {
			if n.Hook == name && n.Gaps {
				return n.Title
			}
		}
		if h := statusHook(a, name); h != nil && h.CatchingUp != nil && h.CatchingUp.Done+h.CatchingUp.Failed != ran {
			ran, since = h.CatchingUp.Done+h.CatchingUp.Failed, time.Now()
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the catch-up stopped after %d runs", ran)
	return ""
}

func TestARunOnAnEventTheDaemonDiedBeforeEndingCanBeCaughtUp(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "notes", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	recordRun(a, occurrence.Of("notes", occurrence.OnEvent, event("m1", "meeting.started", time.Now())), runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning, Deadline: new(time.Now())})
	a = a.reloaded(t)
	caughtUpBy(t, a, "notes")
	if got := gotEvents(a, "notes"); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("caught up with %+v", got)
	}
}

func notificationsOf(t *testing.T, a *App) []notifications.Standing {
	t.Helper()
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if err != nil {
		t.Fatal(err)
	}
	return f.Notifications
}

func TestCatchUpOnEventsReplaysAndStaysGreen(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "notes", "routine.yaml", recordingHook+"each-run: stands-alone\n",
		"read ev; echo \"$ev\" >> got.jsonl; case \"$ev\" in *m2*) exit 1;; esac\n")
	x, err := a.InstalledAutomation("notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m0", "m1", "m2", "m3"} {
		ev := occurrence.Observed{ID: id, Type: "meeting.started", Stream: "cal", At: time.Now().Add(-time.Hour), Data: map[string]any{"title": id}}
		outcome := runstatus.OutcomeFailed
		if id == "m3" {
			outcome = runstatus.OutcomeSuccess
		}
		recordRun(a, occurrence.Of("notes", occurrence.OnEvent, ev), runstatus.Run{StartedAt: time.Now(), Outcome: outcome})
	}
	if e := entryOf(t, a, "notes"); e.Gaps != 3 || e.Health != runstatus.HealthAttention {
		t.Fatalf("before: %+v", e)
	}
	contentGone := ok(asked(a).Gaps(x.Name(), time.Now()))(t)[0]
	kept := filepath.Join(a.Layout.History(), contentGone.Run+".json")
	writeFile(t, kept, strings.Replace(mustRead(t, kept), `"events"`, `"formerly"`, 1))
	told := len(notificationsOf(t, a))
	if told := caughtUpBy(t, a, "notes"); told != "notes: Caught up 1 of 3; 2 failed" {
		t.Fatalf("told %q", told)
	}
	if got := gotEvents(a, "notes"); !slices.Equal(got, []string{"m1", "m2"}) {
		t.Fatalf("replayed %v", got)
	}
	gaps, _ := asked(a).Gaps(x.Name(), time.Now())
	if len(gaps) != 2 || gaps[0].Occurrence != "cal:m0" || gaps[0].Outcome != runstatus.OutcomeMissed || gaps[1].Occurrence != "cal:m2" {
		t.Fatalf("gaps after: %+v", gaps)
	}
	rec, _ := asked(a).RunEntry(gaps[1].Run)
	if rec.Origin != occurrence.CatchUp || len(rec.Events) != 1 || rec.Events[0].Data["title"] != "m2" {
		t.Fatalf("its catch-up record: %+v", rec)
	}
	e := entryOf(t, a, "notes")
	if e.LastRun.Outcome != runstatus.OutcomeSuccess || e.Gaps != 2 {
		t.Fatalf("after: %+v", e)
	}
	for _, n := range notificationsOf(t, a)[told:] {
		if n.Hook == "notes" && !n.Gaps {
			t.Fatalf("a failed catch-up notified: %+v", n)
		}
	}
}

func TestBackfill(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9,17 * * *\"\nautonomator.each-run: stands-alone\n")
	now := time.Now()
	ticked(t, a, "sheet", now)
	d := now.AddDate(0, 0, -3)
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
	days, err := ParseBackfill(day.Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02"), []string{day.Add(-3 * time.Hour).Format("2006-01-02T15:04")}, now)
	if err != nil {
		t.Fatal(err)
	}
	made := ok(asked(a).PlanCatchUp("sheet", days, false, now))(t).Backfill
	if len(made) != 5 {
		t.Fatalf("made %v", made)
	}
	recordRun(a, occurrence.At("sheet", occurrence.Backfill, day.Add(9*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeSuccess})
	recordRun(a, occurrence.At("sheet", occurrence.Backfill, day.Add(17*time.Hour)), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeFailed})
	plan, err := asked(a).PlanCatchUp("sheet", days, false, now)
	take, left := plan.Take, plan.Left
	if err != nil || left != 0 || len(take) != 4 || !take[0].At.Equal(day.Add(-3*time.Hour)) || take[1].Outcome != runstatus.OutcomeFailed || take[2].Run != "" || take[2].Outcome != "" || take[2].Origin != occurrence.Backfill ||
		!take[3].At.Equal(day.AddDate(0, 0, 1).Add(17*time.Hour)) {
		t.Fatalf("plan: %+v %d %v", take, left, err)
	}
	if gaps, _ := asked(a).Gaps(x.Name(), now); len(gaps) != 0 {
		t.Fatalf("a dry run made them: %+v", gaps)
	}
	if _, err := asked(a).PlanCatchUp("sheet", Backfill{}, true, now); err != nil {
		t.Fatal(err)
	}
	if err := a.requestCatchUp(t.Context(), "sheet", made); err != nil {
		t.Fatal(err)
	}
	if gaps, _ := asked(a).Gaps(x.Name(), now); len(gaps) != 4 {
		t.Fatalf("backfilled: %+v", gaps)
	}
	if gaps, _ := asked(a.reloaded(t)).Gaps(x.Name(), now); len(gaps) != 4 {
		t.Fatalf("kept: %+v", gaps)
	}
	login := writePrompt(t, a, "login", "autonomator.schedule: \"0 9 * * *\"\n")
	if _, err := asked(a).PlanCatchUp(login.Name(), Backfill{}, true, now); err == nil {
		t.Fatal("caught up one whose runs supersede")
	}
	month, _ := ParseBackfill(now.AddDate(0, 0, -30).Format("2006-01-02"), "", nil, now)
	every := writePrompt(t, a, "every", "autonomator.schedule: \"* * * * *\"\n")
	if _, err := asked(a).PlanCatchUp(every.Name(), month, false, now); err == nil {
		t.Fatal("backfilled more than 1000 occurrences")
	}
	if _, err := ParseBackfill("", "", []string{now.Add(time.Hour).Format("2006-01-02T15:04")}, now); err == nil {
		t.Fatal("a day after today")
	}
}

func TestALargeBatchThatFailedIsKeptWholeAcrossARestartUntilItWorks(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.each-run: stands-alone\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	var batch []occurrence.Observed
	for i := range 10 {
		ev := event("m"+strconv.Itoa(i), "meeting.started", time.Now())
		ev.Data = map[string]any{"notes": strings.Repeat("x", 2*history.EventsCap)}
		batch = append(batch, ev)
	}
	recordRun(a, occurrence.Of("triage", occurrence.OnEvent, batch...), runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	a = a.reloaded(t)
	if gaps := ok(asked(a).Gaps("triage", time.Now()))(t); len(gaps) != 1 {
		t.Fatalf("its gaps: %+v", gaps)
	}
	n := a.graph.automation("triage")
	its := n.history()
	keeps := func() (whole int) {
		t.Helper()
		must(t, decidedNow(a, its, its.prune))
		for _, ev := range ok(its.runs().From(time.Now().Add(-time.Hour)))(t)[0].Events {
			if ev.Data != nil {
				whole++
			}
		}
		return whole
	}
	why, _, err := n.recall(n.openGaps(time.Now())[0])
	if err != nil || why.Len() != len(batch) || keeps() != len(batch) {
		t.Fatalf("it would run again for %d, and keeps %d, of %d", why.Len(), keeps(), len(batch))
	}
	path := ok(a.InstalledAutomation("triage"))(t).Path()
	was := mustRead(t, path)
	for what, change := range map[string]func(){
		"its file can't be read": func() { writeFile(t, path, "---\nautonomator.on: [\n---\nGo.\n") },
		"its file is taken out":  func() { must(t, os.Remove(path)) },
	} {
		change()
		loaded(a)
		if left := keeps(); left != len(batch) {
			t.Errorf("while %s, it keeps %d of %d", what, left, len(batch))
		}
		writeFile(t, path, was)
		loaded(a)
		if open := n.openGaps(time.Now()); len(open) != 1 {
			t.Errorf("once that's over, after %s, its gaps are %+v", what, open)
		}
	}
	recordRun(a, why, runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	if left := keeps(); left != 1 {
		t.Fatalf("once it worked, it still keeps %d", left)
	}
}

func TestABatchKeptInPartIsCaughtUpOnForWhatIsLeftAndSaysWhatIsLost(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{}, 9)}
	close(m.gate)
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "sheet", "sheet.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.each-run: stands-alone\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	var batch []occurrence.Observed
	for i := range 4 {
		ev := event("m"+strconv.Itoa(i), "meeting.started", time.Now().Add(-2*time.Hour))
		ev.Data = map[string]any{"notes": strings.Repeat("x", history.EventsCap/3)}
		batch = append(batch, ev)
	}
	at := time.Now().Add(-2 * time.Hour)
	recordRun(a, occurrence.Of("sheet", occurrence.OnEvent, batch...), runstatus.Run{StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeFailed, Reason: "it broke"})
	n := loaded(a).automation("sheet")
	looksBack(n.history())
	for _, window := range []string{"1h", "24h"} {
		changeSetting(t, a, "automations.sheet.catch-up-window", window)
		loaded(a)
		must(t, decidedNow(a, n.history(), n.history().prune))
	}
	for _, round := range []string{"what is left", "what is lost"} {
		t.Run(round, func(t *testing.T) {
			b := a.reloaded(t)
			useModel(t, b, m)
			startDaemon(t, b, "sheet")
			must(t, NewClient(b.Layout).StartCatchUp(t.Context(), "sheet", nil))
			waitUntil(t, "its catch-up over", func() bool { return !b.graph.automation("sheet").catchesUp() && !b.graph.runsOrWillRun("sheet") })
			var got []string
			for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: "sheet"}))(t) {
				for _, ev := range ok(b.runEntry(r.ID))(t).Events {
					if r.Outcome == runstatus.OutcomeSuccess {
						got = append(got, ev.ID)
					}
				}
			}
			if !slices.Equal(got, []string{"m2", "m3"}) {
				t.Fatalf("it's caught up on for %q", got)
			}
			gaps := b.graph.automation("sheet").openGaps(time.Now())
			if len(gaps) != 1 || !gaps[0].Has(batch[0]) || !gaps[0].Has(batch[1]) || gaps[0].Has(batch[2]) || !strings.Contains(gaps[0].Last.Reason, "kept") {
				t.Fatalf("what's lost isn't said: %+v", gaps)
			}
		})
	}
}

func TestAGapOutsideAShorterWindowIsBackOnceTheWindowIsLongAgain(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\neach-run: stands-alone\n", "true\n")
	missedAt(t, a, "sheet", hoursAgo(5))
	n := loaded(a).automation("sheet")
	gapsAre := func(window string, want int) {
		t.Helper()
		changeSetting(t, a, "automations.sheet.catch-up-window", window)
		loaded(a)
		must(t, decidedNow(a, n.history(), n.history().prune))
		must(t, ranByHand(a, n.history().looker))
		if open := ok(asked(a).Gaps("sheet", time.Now()))(t); len(open) != want {
			t.Fatalf("in the last %s its gaps are %+v", window, open)
		}
	}
	gapsAre("24h", 1)
	gapsAre("1h", 0)
	gapsAre("24h", 1)
}

func TestABackfillFromBeforeTheWindowStaysAGapAcrossRestartsUntilItWorks(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\neach-run: stands-alone\n", "echo ran >> ran\n[ -e works ]\n")
	old := time.Now().AddDate(0, 0, -60).Truncate(time.Hour)
	must(t, a.requestCatchUp(t.Context(), "sheet", []time.Time{old}))
	gapsAre := func(want ...runstatus.Outcome) {
		t.Helper()
		var is []runstatus.Outcome
		for _, g := range ok(asked(a).Gaps("sheet", time.Now()))(t) {
			if g.Occurrence == occurrence.Key(old) {
				is = append(is, g.Outcome)
			}
		}
		if !slices.Equal(is, want) {
			t.Fatalf("its gap: %q, want %q", is, want)
		}
	}
	catchesUpUntilItRan := func(times int, asks func()) {
		t.Helper()
		daemonUntil(t, a, "its catch-up over", func() bool {
			if asks != nil && statusHook(a, "sheet") != nil {
				asks()
				asks = nil
			}
			ran, _ := os.ReadFile(filepath.Join(a.Layout.ProgramData("sheet"), "ran"))
			return asks == nil && strings.Count(string(ran), "ran") == times && !a.graph.automation("sheet").catchesUp()
		})
		a = a.reloaded(t)
	}
	gapsAre("")
	a.graph.savedAtStop()
	a = a.reloaded(t)
	gapsAre("")
	catchesUpUntilItRan(1, nil)
	gapsAre(runstatus.OutcomeFailed)
	touch(t, filepath.Join(a.Layout.ProgramData("sheet"), "works"))
	catchesUpUntilItRan(2, func() { must(t, NewClient(a.Layout).StartCatchUp(t.Context(), "sheet", nil)) })
	gapsAre()
}

func TestCatchUpTakesThe20Oldest(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "timesheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n",
		"echo \"$PA_TRIGGER $PA_FOR\" >> ran\n[ $(( $(wc -l < ran) % 3 )) -ne 0 ]\n")
	x, err := a.InstalledAutomation("timesheet")
	if err != nil {
		t.Fatal(err)
	}
	occ := hourlyGaps(t, a, "timesheet", 23)
	if plan, err := asked(a).PlanCatchUp(x.Name(), Backfill{}, false, time.Now()); err != nil || len(plan.Take) != 20 || plan.Left != 3 || plan.Take[0].Occurrence != occ[0] {
		t.Fatalf("plan: %d %d %v", len(plan.Take), plan.Left, err)
	}
	if told := caughtUpBy(t, a, "timesheet"); told != "timesheet: Caught up 14 of 20; 6 failed" {
		t.Fatalf("told %q", told)
	}
	b, _ := os.ReadFile(filepath.Join(a.Layout.ProgramData("timesheet"), "ran"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i, line := range lines {
		origin, at, _ := strings.Cut(line, " ")
		got, _ := time.Parse(time.RFC3339, at)
		if want, _ := time.Parse(time.RFC3339, occ[i]); origin != occurrence.CatchUp || !got.Equal(want) {
			t.Fatalf("run %d was %q, want the catch-up of %s", i, line, occ[i])
		}
	}
	if len(lines) != 20 {
		t.Fatalf("ran %d, want the oldest 20", len(lines))
	}
	if ns := notificationsOf(t, a); len(ns) != 1 || ns[0].Source != notifications.SourceSystem || ns[0].Body != "9 gaps left." {
		t.Fatalf("its end is told once: %+v", ns)
	}
}

func TestTheDaemonCatchesUpUntilStopped(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "sleep 30\n")
	hourlyGaps(t, a, "sheet", 3)
	startDaemon(t, a, "sheet")
	ctx := context.Background()
	if err := NewClient(a.Layout).StartCatchUp(ctx, "sheet", nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "it catches up", func() bool { h := statusHook(a, "sheet"); return h != nil && h.CatchingUp != nil })
	if err := NewClient(a.Layout).StartCatchUp(ctx, "sheet", nil); err == nil {
		t.Fatal("a second catch-up started while one runs")
	}
	stopped, err := NewClient(a.Layout).Stop(ctx, "sheet")
	if err != nil || stopped.Outcome != runstatus.OutcomeStopped || stopped.Reason != "its catch-up stopped; the gaps it didn't run stay gaps" {
		t.Fatalf("stopped: %+v %v", stopped, err)
	}
	waitUntil(t, "the catch-up's end told", func() bool {
		ns := notificationsOf(t, a)
		return len(ns) == 1 && ns[0].Title == "sheet: Stopped: caught up 0 of 3, 3 not run"
	})
}

func TestACatchUpTheDaemonStoppedInGoesOnWhenItStarts(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "exit 0\n")
	hourlyGaps(t, a, "sheet", 3)
	if err := a.change(&catchUpRequested{Name: "sheet", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	b := a.reloaded(t)
	startDaemon(t, b, "sheet")
	waitUntil(t, "its catch-up told", func() bool {
		ns := notificationsOf(t, b)
		return len(ns) == 1 && ns[0].Title == "sheet: Caught up 3 of 3"
	})
	if h := statusHook(b, "sheet"); h.CatchingUp != nil || h.Gaps != 0 {
		t.Fatalf("after: %+v", h)
	}
}

func TestACatchUpWhoseEndWasToldBeforeTheDaemonDiedIsToldOnce(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "exit 0\n")
	occ := hourlyGaps(t, a, "sheet", 3)
	for round := range 2 {
		must(t, a.change(&changeOf[*automation]{a.graph.automation("sheet"), func(w state.Write, n *automation) error { return n.told.Holds(w, toldOfGaps{}) }}))
		must(t, a.change(&catchUpRequested{Name: "sheet", At: time.Now()}))
		a.graph.savedAtStop()
		for died := range 2 {
			b := a.reloaded(t)
			n := b.graph.automation("sheet")
			looksBack(n.history())
			must(t, b.change(&dismissedGaps{Name: "sheet", Occurrences: occ}))
			must(t, decidedNow(b, n, n.settlesItsGaps))
			must(t, decidedNow(b, b.graph.notifyTool(), b.graph.notifyTool().saysHowCatchUpsWent))
			if told := len(notificationsOf(t, b)); n.catchesUp() || told != round+1 {
				t.Fatalf("catch-up %d, after %d crashes: it still catches up: %v, told %d times", round, died, n.catchesUp(), told)
			}
		}
		time.Sleep(time.Second)
	}
}

func TestACatchUpAskedForBeforeTheClockWasSetBackIsToldOnce(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "exit 0\n")
	occ := hourlyGaps(t, a, "sheet", 3)
	n := a.graph.automation("sheet")
	looksBack(n.history())
	must(t, a.change(&catchUpRequested{Name: "sheet", At: time.Now().Add(2 * time.Hour)}))
	must(t, a.change(&dismissedGaps{Name: "sheet", Occurrences: occ}))
	must(t, decidedNow(a, n, n.settlesItsGaps))
	for range 3 {
		must(t, decidedNow(a, a.graph.notifyTool(), a.graph.notifyTool().saysHowCatchUpsWent))
	}
	if told := len(notificationsOf(t, a)); n.catchesUp() || told != 1 {
		t.Fatalf("it still catches up: %v, told %d times", n.catchesUp(), told)
	}
}

func TestACatchUpIsOverWithItsLastGapWhateverElseRuns(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\n")
	writePrompt(t, a, "other", "")
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	hourlyGaps(t, a, "sheet", 1)
	listen(t, a)
	defer close(m.gate)
	askedToRun(a, "other")
	<-m.started
	x := a.graph.automation("sheet")
	must(t, a.requestCatchUp(t.Context(), "sheet", nil))
	must(t, a.change(&dismissedGaps{Name: "sheet", Occurrences: []string{x.toCatchUpOn()[0].Key()}, At: time.Now()}))
	waitUntil(t, "its end", func() bool { return !x.catchesUp() })
	if told := notificationsOf(t, a); len(told) != 1 || !strings.Contains(told[0].Title, "Caught up 0 of ") {
		t.Fatalf("told %+v", told)
	}
}

type holdsItsTurn chan struct{}

func (h holdsItsTurn) Does(context.Context) dispatch.Went { <-h; return dispatch.Went{} }
func (holdsItsTurn) NothingLeft() bool                    { return false }
func (holdsItsTurn) MayBegin() bool                       { return true }
func (holdsItsTurn) IsFor(occurrence.Actual)              {}
func (h holdsItsTurn) HeldUp() dispatch.Work              { return h }
func (holdsItsTurn) Queued(time.Time)                     {}
func (holdsItsTurn) Dropped(state.Write, error)           {}

func TestACatchUpDoesntAskTwiceForAGapWhoseRunShowsNoLineYet(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "true\n")
	setEnabled(t, a, "sheet", true)
	occ := hourlyGaps(t, a, "sheet", 3)
	must(t, a.requestCatchUp(t.Context(), "sheet", nil))
	n := a.graph.automation("sheet")
	asksFor := func() *dispatch.Job {
		t.Helper()
		job := n.catchesUpOnItsGaps().job
		if job == nil {
			t.Fatal("it asks for nothing")
		}
		return job
	}
	first, held := *asksFor(), make(holdsItsTurn)
	first.Work = held
	must(t, a.graph.disp.Take(t.Context(), first))
	if next := asksFor().Why.Key(); first.Why.Key() != occ[0] || next != occ[1] {
		t.Errorf("it asks for %s, then %s, of %v", first.Why.Key(), next, occ)
	}
	close(held)
	a.graph.disp.Going.Wait()
}
