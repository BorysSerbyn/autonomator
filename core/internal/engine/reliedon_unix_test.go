//go:build unix

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestATimeThatPassesWhileWhatItReliesOnIsRedIsAGapOnlyIfEachRunCounts(t *testing.T) {
	a := testApp(t)
	const hourly = "schedule: \"0 * * * *\"\nstaleness: 10m\nrelies-on: [analysis]\n"
	trustedProgram(t, a, "analysis", "", "true\n")
	trustedProgram(t, a, "sheet", hourly+"each-run: stands-alone\n", "true\n")
	trustedProgram(t, a, "report", hourly, "true\n")
	for _, name := range []string{"analysis", "sheet", "report"} {
		setEnabled(t, a, name, true)
	}
	hour := time.Now().Truncate(time.Hour)
	due := func(h int) time.Time { return hour.Add(time.Duration(h) * time.Hour) }
	ran := func(name string, h int, o runstatus.Outcome) {
		recordRun(a, occurrence.At(name, occurrence.OnEvent, due(h)), runstatus.Run{StartedAt: due(h), Outcome: o})
	}
	tick := ticksOf(t, a)
	tick(due(-4).Add(-time.Minute))
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: due(-4), Outcome: runstatus.OutcomeFailed})
	tick(due(-4).Add(time.Minute))
	tick(time.Now())
	for _, name := range []string{"sheet", "report"} {
		if e := entryOf(t, a, name); e.Health != runstatus.HealthError || e.NextRunAt != nil || !a.graph.toDo(name).items.Empty() && name == "report" {
			t.Fatalf("held back: %+v", e)
		}
		if runs, _ := history.List(a.Layout.History(), history.Filter{Hook: name}); len(runs) != 0 {
			t.Fatalf("held back, %s ran, or says it didn't: %+v", name, runs)
		}
	}
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	if e := entryOf(t, a, "report"); e.Health != runstatus.HealthOK || e.Gaps != 0 {
		t.Fatalf("well again, what it was held back from leaves nothing: %+v", e)
	}
	if e := entryOf(t, a, "sheet"); e.Health != runstatus.HealthAttention || e.Gaps != 5 || !e.OldestGap.At.Equal(due(-4)) {
		t.Fatalf("well again, each time it was held back is a gap: %+v", e)
	}
	ran("sheet", -4, runstatus.OutcomeSuccess)
	if e := entryOf(t, a, "sheet"); e.Gaps != 4 {
		t.Fatalf("one gap ran: %+v", e)
	}
}

func TestAnEventThatComesWhileItsHeldBackIsAGapToCatchUpOnIfEachRunCounts(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	setEnabled(t, a, "analysis", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addOnEvents(t, a, "sheet", "routine.yaml", recordingHook+"relies-on: [analysis]\neach-run: stands-alone\n", "cat >> got.jsonl\n")
	addOnEvents(t, a, "report", "routine.yaml", recordingHook+"relies-on: [analysis]\n", "cat >> got.jsonl\n")
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	hear(listen(t, a), "cal", event("m1", "meeting.started", time.Now()))
	told := len(notificationsOf(t, a))
	for name, want := range map[string]int{"sheet": 1, "report": 0} {
		if gaps, err := asked(a).Gaps(name, time.Now()); err != nil || len(gaps) != want || !a.graph.toDo(name).items.Empty() && want == 0 || len(gotEvents(a, name)) != 0 {
			t.Fatalf("held back, %s has the gaps %+v, %v", name, gaps, err)
		}
	}
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	a = a.reloaded(t)
	caughtUpBy(t, a, "sheet")
	if got := gotEvents(a, "sheet"); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("caught up on %v", got)
	}
	for _, n := range notificationsOf(t, a)[told:] {
		if n.Hook != "analysis" && !n.Gaps {
			t.Fatalf("being held back was told: %+v", n)
		}
	}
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

func TestARunWaitingAsWhatItReliesOnTurnsRedEndsWithNoFailure(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "analysis", "", "true\n")
	trustedProgram(t, a, "sheet", "on: {stream: app-events}\nrelies-on: [analysis]\n", "true\n")
	setEnabled(t, a, "analysis", true)
	setEnabled(t, a, "sheet", true)
	j := waitsInLine(a, dispatch.Job{Why: occurrence.Of("sheet", occurrence.OnEvent, occurrence.Observed{ID: "1", Stream: "app-events"})})
	recordRan(t, a, "analysis", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed})
	n := a.graph.automation("sheet")
	if _, runs := (admission{n}).Admits(t.Context(), j); runs {
		t.Fatal("it was let through while what it relies on is red")
	}
	hearsWhatRan(a, "sheet")
	if last := n.lastRun(); last == nil || last.Outcome.Health() != runstatus.HealthOK || !n.toDo().items.Empty() {
		t.Fatalf("it ended as %+v, and still has %+v to run", last, n.toDo().items.Waiting())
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
	by := a.graph.externalApp("photos").mayBeKeptOpenFor()
	if names := namesOf(app.Dependents, false); !slices.Equal(names, []string{"analysis"}) || len(by) != 1 || by[0].Name() != "analysis" {
		t.Fatalf("photos is needed by %q, and may be kept open for %+v", names, by)
	}
	if keeps := a.graph.externalApp("photos").keptOpenFor(); len(keeps) != 0 {
		t.Fatalf("it's kept open for %+v, though only a paused one needs it", keeps)
	}
}
