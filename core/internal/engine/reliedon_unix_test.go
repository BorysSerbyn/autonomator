//go:build unix

package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWhatComesDueWhileWhatItReliesOnIsRedRunsOnceItsWellAgain(t *testing.T) {
	a := testApp(t)
	const hourly = "schedule: \"0 * * * *\"\nstaleness: 100h\nrelies-on: [analysis]\n"
	trustedProgram(t, a, "analysis", "", "true\n")
	trustedProgram(t, a, "sheet", hourly+"each-run: stands-alone\n", "true\n")
	trustedProgram(t, a, "report", hourly, "true\n")
	for _, name := range []string{"analysis", "sheet", "report"} {
		setEnabled(t, a, name, true)
	}
	tick := ticksOf(t, a)
	tick(hoursAgo(4).Add(-time.Minute))
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: hoursAgo(4), Outcome: runstatus.OutcomeFailed})
	for h := range 5 {
		tick(hoursAgo(4 - h).Add(time.Second))
	}
	tookTimeFor := func(name string) (times []string) {
		for _, r := range ok(history.List(a.Layout.History(), history.Filter{Hook: name}))(t) {
			if r.Outcome != runstatus.OutcomeMissed {
				times = append(times, r.Occurrence)
			}
		}
		return times
	}
	passedOver := map[string]int{"sheet": 4, "report": 0}
	for name, gaps := range passedOver {
		if e := entryOf(t, a, name); e.Health != runstatus.HealthError || e.NextRunAt != nil || e.Gaps != gaps || len(tookTimeFor(name)) != 0 || len(a.graph.automation(name).waits()) != 1 {
			t.Fatalf("held back: %+v, waits for %v", e, a.graph.automation(name).waits())
		}
	}
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	for range 2 {
		tick(time.Now())
	}
	for name, gaps := range passedOver {
		if e := entryOf(t, a, name); e.Gaps != gaps || gaps > 0 && !e.OldestGap.At.Equal(hoursAgo(4)) || !slices.Equal(tookTimeFor(name), []string{occurrence.Key(hoursAgo(0))}) {
			t.Fatalf("well again, it ran for %v: %+v", tookTimeFor(name), e)
		}
	}
	recordRun(a, occurrence.At("sheet", occurrence.OnEvent, hoursAgo(4)), runstatus.Run{StartedAt: hoursAgo(4), Outcome: runstatus.OutcomeSuccess})
	if e := entryOf(t, a, "sheet"); e.Gaps != 3 {
		t.Fatalf("one gap ran: %+v", e)
	}
}

func TestAnEventThatComesWhileItsHeldBackRunsOnceOnceItCan(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	setEnabled(t, a, "analysis", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addOnEvents(t, a, "sheet", "routine.yaml", recordingHook+"relies-on: [analysis]\neach-run: stands-alone\n", "cat >> got.jsonl\n")
	addOnEvents(t, a, "report", "routine.yaml", recordingHook+"relies-on: [analysis]\n", "cat >> got.jsonl\n")
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	p := listen(t, a)
	hear(p, "cal", event("m1", "meeting.started", time.Now()))
	told := len(notificationsOf(t, a))
	for _, name := range []string{"sheet", "report"} {
		if gaps := ok(asked(a).Gaps(name, time.Now()))(t); len(gaps) != 0 || len(a.graph.automation(name).waits()) != 1 || len(gotEvents(a, name)) != 0 {
			t.Fatalf("held back, %s has the gaps %+v, and ran for %v", name, gaps, gotEvents(a, name))
		}
	}
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	for _, name := range []string{"sheet", "report"} {
		waitUntil(t, name+"'s run, before the clock ticks again", func() bool { return a.graph.automation(name).waitsForNothing() && !a.graph.runsOrWillRun(name) })
		if got := gotEvents(a, name); !slices.Equal(got, []string{"m1"}) {
			t.Fatalf("%s ran for %v", name, got)
		}
	}
	for _, n := range notificationsOf(t, a)[told:] {
		if n.Hook != "analysis" {
			t.Fatalf("being held back was told: %+v", n)
		}
	}
}

func TestATimeThatComesWhileItsHeldBackRunsBeforeTheClockTicksAgain(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	setEnabled(t, a, "analysis", true)
	addOnEvents(t, a, "sheet", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"* * * * *\"\nstaleness: 24h\nrelies-on: [analysis]\n", "true\n")
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	tick, due := ticksOf(t, a), time.Now().Truncate(time.Minute)
	a.graph.automation("sheet").isAsOf(a, due)
	tick(due.Add(-15 * time.Second))
	tick(due.Add(15 * time.Second))
	if runs := timesOf(t, a, "sheet"); len(runs) != 0 {
		t.Fatalf("held back, it ran %q", runs)
	}
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	waitUntil(t, "its run", func() bool {
		return slices.Equal(timesOf(t, a, "sheet"), []string{due.Local().Format("15:04 ") + "success"})
	})
}

func TestAfterAFailureWhatReliesOnItWaitsUntilOneOfItsRunsSucceeds(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	trustedProgram(t, a, "report", "relies-on: [analysis]\n", "true\n")
	setEnabled(t, a, "analysis", true)
	setEnabled(t, a, "report", true)
	began := time.Now().Add(-time.Hour)
	for i, c := range []struct {
		ran   runstatus.Outcome
		waits bool
	}{
		{runstatus.OutcomeStopped, false},
		{runstatus.OutcomeFailed, true},
		{runstatus.OutcomeStopped, true},
		{runstatus.OutcomeRunning, true},
		{runstatus.OutcomeSuccess, false},
		{runstatus.OutcomeRunning, false},
	} {
		at := began.Add(time.Duration(i) * time.Minute)
		run := runstatus.Run{StartedAt: at, Outcome: c.ran}
		if c.ran == runstatus.OutcomeRunning {
			run.Deadline = new(time.Now().Add(time.Hour))
		} else {
			run.FinishedAt = &at
		}
		recordRan(t, a, "analysis", run)
		held := a.graph.automation("report").assess().keepsItFromRunning()
		if e := entryOf(t, a, "report"); (len(held) > 0) != c.waits || (e.Health == runstatus.HealthError) != c.waits {
			t.Fatalf("%d, once analysis is %s: held back by %v, and %s", i, c.ran, held, e.Health)
		}
		if c.ran != runstatus.OutcomeFailed && entryOf(t, a, "analysis").Health == runstatus.HealthError {
			t.Fatalf("%d, once it's %s, analysis itself is still red", i, c.ran)
		}
	}
}

func TestARunWaitsWhileWhatItReliesOnIsRed(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	trustedProgram(t, a, "sheet", "on: {stream: app-events}\nrelies-on: [analysis]\n", "true\n")
	setEnabled(t, a, "analysis", true)
	setEnabled(t, a, "sheet", true)
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	n := a.graph.automation("sheet")
	isHeldUp(t, n, occurrence.Observed{ID: "1", At: time.Now(), Stream: "app-events"})
	if last := n.lastRun(); last == nil || last.Outcome != runstatus.OutcomeQueued || !strings.Contains(last.Reason, "analysis") || len(n.waits()) != 1 {
		t.Fatalf("its last run: %+v, and waiting: %+v", last, n.waits())
	}
}

func TestWhatAnAutomationNeedsIsntNeededByTheOneThatReliesOnIt(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	trustedProgram(t, a, "analysis", "needs: [photos]\n", "true\n")
	trustedProgram(t, a, "report", "relies-on: [analysis]\n", "true\n")
	setEnabled(t, a, "report", true)
	setEnabled(t, a, "analysis", false)
	app, err := asked(a).AppView("photos")
	if err != nil {
		t.Fatal(err)
	}
	if names := namesOf(app.Dependents, false); !slices.Equal(names, []string{"analysis"}) {
		t.Fatalf("photos is needed by %q", names)
	}
	for _, enabled := range []bool{false, true} {
		setEnabled(t, a, "analysis", enabled)
		if by := evaluating.Now(a.graph.externalApp("photos").keptOpenByEach()); !slices.Equal(by, []bool{enabled}) {
			t.Fatalf("with the one that needs it on: %v, it's kept open: %v", enabled, by)
		}
	}
}
