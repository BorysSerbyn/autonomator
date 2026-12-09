//go:build unix

package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// planFixture is a history of a schedule's runs and a hook's, at fixed
// times: what gaps and catch-up plans are worked out from.
func planFixture(t *testing.T) (a *App, now time.Time) {
	t.Helper()
	a = testApp(t)
	now = time.Date(2026, 11, 18, 12, 30, 0, 0, time.Local)
	at := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.Local) }
	record := func(name string, occ occurrence.Occurrence, outcome runstatus.Outcome) {
		t.Helper()
		started := occ.At.Add(time.Minute)
		recordRun(a, nil, name, occ, runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: outcome}, nil)
	}

	// Hourly, standing alone: failures, a stop, successes, a pause, a run
	// as of an occurrence and one dismissed.
	writeGapsRoutine(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.each-run: stands-alone\n")
	turnOn(t, a, "sheet", "0 * * * *", at(17, 6).Add(-time.Minute))
	tick(t, a, scheduler.Job{Name: "sheet", Schedule: "0 * * * *", StandsAlone: true}, at(17, 14).Add(time.Minute))
	tick(t, a, scheduler.Job{Name: "sheet", Schedule: "0 * * * *", Enabled: true, StandsAlone: true}, at(17, 18).Add(time.Minute))
	record("sheet", occurrence.New(occurrence.Schedule, at(17, 7)), runstatus.OutcomeFailed)
	record("sheet", occurrence.New(occurrence.Schedule, at(17, 8)), runstatus.OutcomeSuccess)
	record("sheet", occurrence.New(occurrence.Schedule, at(17, 9)), runstatus.OutcomeStopped)
	record("sheet", occurrence.New(occurrence.Schedule, at(18, 10)), runstatus.OutcomeSuccess)
	record("sheet", occurrence.New(occurrence.CatchUp, at(17, 20)), runstatus.OutcomeSuccess)
	record("sheet", occurrence.New(occurrence.Schedule, at(18, 11)), runstatus.OutcomeFailed)
	sheet, err := a.Find("sheet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Dismiss(sheet, occurrence.Key(at(17, 21)), false, now); err != nil {
		t.Fatal(err)
	}

	// Weekdays at 9, on for weeks: more gaps than one catch-up takes.
	writeGapsRoutine(t, a, "daily", "autonomator.schedule: \"0 9 * * 1-5\"\nautonomator.staleness: 1h\nautonomator.each-run: stands-alone\n")
	turnOn(t, a, "daily", "0 9 * * 1-5", at(1, 0))
	record("daily", occurrence.New(occurrence.Schedule, at(16, 9)), runstatus.OutcomeSuccess)

	// A hook standing alone: events missed, failed and run.
	addWatcher(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addHook(t, a, "on-cal", hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: cal}\neach-run: stands-alone\n", "true\n")
	turnOn(t, a, "on-cal", "", at(17, 0))
	for i, o := range []runstatus.Outcome{runstatus.OutcomeMissed, runstatus.OutcomeFailed, runstatus.OutcomeSuccess, runstatus.OutcomeMissed} {
		ev := watchers.Event{ID: fmt.Sprintf("e%d", i), Type: "meeting", Watcher: "cal", At: at(17, 10+i)}
		record("on-cal", hooks.Occurrence(occurrence.Event, ev), o)
	}
	return a, now
}

// planText is name's gaps and what a catch-up of it would take.
func planText(t *testing.T, a *App, name string, hook bool, now time.Time) string {
	t.Helper()
	find := a.Find
	if hook {
		find = a.FindHook
	}
	x, err := find(name)
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := a.Gaps(x, now)
	if err != nil {
		t.Fatal(err)
	}
	take, left, err := a.CatchUpPlan(x, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	line := func(gs []runstatus.Gap) string {
		var out []string
		for _, g := range gs {
			out = append(out, fmt.Sprintf("%s/%s/%s", g.At.Local().Format("01-02T15"), g.Trigger, g.Outcome))
		}
		return strings.Join(out, " ")
	}
	return fmt.Sprintf("gaps: %s\ntake: %s\nleft: %d\n", line(gaps), line(take), left)
}

// Gaps and catch-up plans worked out from fixed histories are those the
// scheduler and the hooks' dispatcher worked out apart (before they shared
// one dispatcher and a trigger).
func TestGapAndCatchUpPlans(t *testing.T) {
	a, now := planFixture(t)
	var got strings.Builder
	for _, c := range []struct {
		name string
		hook bool
	}{{"sheet", false}, {"daily", false}, {"on-cal", true}} {
		fmt.Fprintf(&got, "%s\n%s", c.name, planText(t, a, c.name, c.hook, now))
	}
	if want := wantPlans; got.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", got.String(), want)
	}
}

// wantPlans are the plans before.
const wantPlans = `sheet
gaps: 11-17T06/schedule/missed 11-17T07/schedule/failed 11-17T09/schedule/stopped 11-17T10/schedule/missed 11-17T11/schedule/missed 11-17T12/schedule/missed 11-17T13/schedule/missed 11-17T14/schedule/missed 11-17T19/schedule/missed 11-17T22/schedule/missed 11-17T23/schedule/missed 11-18T00/schedule/missed 11-18T01/schedule/missed 11-18T02/schedule/missed 11-18T03/schedule/missed 11-18T04/schedule/missed 11-18T05/schedule/missed 11-18T06/schedule/missed 11-18T07/schedule/missed 11-18T08/schedule/missed 11-18T09/schedule/missed 11-18T11/schedule/failed
take: 11-17T06/schedule/missed 11-17T07/schedule/failed 11-17T09/schedule/stopped 11-17T10/schedule/missed 11-17T11/schedule/missed 11-17T12/schedule/missed 11-17T13/schedule/missed 11-17T14/schedule/missed 11-17T19/schedule/missed 11-17T22/schedule/missed 11-17T23/schedule/missed 11-18T00/schedule/missed 11-18T01/schedule/missed 11-18T02/schedule/missed 11-18T03/schedule/missed 11-18T04/schedule/missed 11-18T05/schedule/missed 11-18T06/schedule/missed 11-18T07/schedule/missed 11-18T08/schedule/missed
left: 2
daily
gaps: 11-05T09/schedule/missed 11-06T09/schedule/missed 11-09T09/schedule/missed 11-10T09/schedule/missed 11-11T09/schedule/missed 11-12T09/schedule/missed 11-13T09/schedule/missed 11-17T09/schedule/missed 11-18T09/schedule/missed
take: 11-05T09/schedule/missed 11-06T09/schedule/missed 11-09T09/schedule/missed 11-10T09/schedule/missed 11-11T09/schedule/missed 11-12T09/schedule/missed 11-13T09/schedule/missed 11-17T09/schedule/missed 11-18T09/schedule/missed
left: 0
on-cal
gaps: 11-17T10/event/missed 11-17T11/event/failed 11-17T13/event/missed
take: 11-17T10/event/missed 11-17T11/event/failed 11-17T13/event/missed
left: 0
`
