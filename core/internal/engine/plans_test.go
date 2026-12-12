//go:build unix

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func planFixture(t *testing.T) (a *App, now time.Time) {
	t.Helper()
	a = testApp(t)
	now = time.Date(2026, 11, 18, 12, 30, 0, 0, time.Local)
	at := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.Local) }
	record := func(occ occurrence.Actual, outcome runstatus.Outcome) {
		t.Helper()
		started := occ.At().Add(time.Minute)
		record(a, occ, runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: outcome})
	}

	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.each-run: stands-alone\n")
	turnOn(t, a, "sheet", "0 * * * *", at(17, 6).Add(-time.Minute))
	tick(t, a, job{Name: "sheet", Schedule: "0 * * * *", StandsAlone: true}, at(17, 14).Add(time.Minute))
	tick(t, a, job{Name: "sheet", Schedule: "0 * * * *", Enabled: true, StandsAlone: true}, at(17, 18).Add(time.Minute))
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 7)), runstatus.OutcomeFailed)
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 8)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 9)), runstatus.OutcomeStopped)
	record(occurrence.At("sheet", occurrence.OnEvent, at(18, 10)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.CatchUp, at(17, 20)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.OnEvent, at(18, 11)), runstatus.OutcomeFailed)
	sheet, err := a.Find("sheet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Dismiss(sheet, occurrence.Key(at(17, 21)), false, now); err != nil {
		t.Fatal(err)
	}

	writePrompt(t, a, "daily", "autonomator.schedule: \"0 9 * * 1-5\"\nautonomator.staleness: 1h\nautonomator.each-run: stands-alone\n")
	turnOn(t, a, "daily", "0 9 * * 1-5", at(1, 0))
	record(occurrence.At("daily", occurrence.OnEvent, at(16, 9)), runstatus.OutcomeSuccess)

	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addHook(t, a, "on-cal", hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: cal}\neach-run: stands-alone\n", "true\n")
	turnOn(t, a, "on-cal", "", at(17, 0))
	for i, o := range []runstatus.Outcome{runstatus.OutcomeMissed, runstatus.OutcomeFailed, runstatus.OutcomeSuccess, runstatus.OutcomeMissed} {
		ev := occurrence.Observed{ID: fmt.Sprintf("e%d", i), Type: "meeting", Stream: "cal", At: at(17, 10+i)}
		record(occurrence.Of("on-cal", occurrence.OnEvent, ev), o)
	}
	return a, now
}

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
			out = append(out, fmt.Sprintf("%s/%s/%s", g.At.Local().Format("01-02T15"), g.Origin, g.Outcome))
		}
		return strings.Join(out, " ")
	}
	return fmt.Sprintf("gaps: %s\ntake: %s\nleft: %d\n", line(gaps), line(take), left)
}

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

func TestRecordsFromBeforeOriginsStillMatch(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.each-run: stands-alone\n")
	at := func(h int) time.Time { return time.Date(2026, 11, 17, h, 0, 0, 0, time.UTC) }
	turnOn(t, a, "sheet", "0 * * * *", at(9).Add(-time.Minute))
	written := func(h int, outcome runstatus.Outcome) string {
		return fmt.Sprintf(`{
  "id": "sheet/2026-11-17T%[1]d0100",
  "routine": "sheet",
  "origin": "schedule",
  "occurrenceId": "schedule:2026-11-17T%[1]d:00:00",
  "for": "2026-11-17T%[1]d:00:00Z",
  "occurrence": "2026-11-17T%[1]d:00:00Z",
  "startedAt": "2026-11-17T%[1]d:01:00Z",
  "finishedAt": "2026-11-17T%[1]d:01:00Z",
  "outcome": "%[2]s"
}`, h, outcome)
	}
	dir := filepath.Join(a.Layout.History(), "sheet")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for h, o := range map[int]runstatus.Outcome{10: runstatus.OutcomeSuccess, 11: runstatus.OutcomeFailed, 12: runstatus.OutcomeMissed} {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("2026-11-17T%d0100.json", h)), []byte(written(h, o)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	x, err := a.Find("sheet")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{10, 12} {
		recordMissed(a, x, occurrence.At("sheet", occurrence.OnEvent, at(h)), droppedRun("not run"))
	}
	if runs, err := history.List(a.Layout.History(), history.Filter{Routine: "sheet"}); err != nil || len(runs) != 3 {
		t.Fatalf("recorded again: %+v %v", runs, err)
	}
	gaps := fmt.Sprintf("%s/schedule/missed %s/schedule/failed %s/schedule/missed",
		at(9).Local().Format("01-02T15"), at(11).Local().Format("01-02T15"), at(12).Local().Format("01-02T15"))
	if got := planText(t, a, "sheet", false, at(13).Add(30*time.Minute)); got != "gaps: "+gaps+"\ntake: "+gaps+"\nleft: 0\n" {
		t.Fatalf("plan:\n%s", got)
	}
	started := at(13).Add(time.Minute)
	record(a, occurrence.At("sheet", occurrence.OnEvent, at(13)), runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSuccess})
	if b, err := os.ReadFile(filepath.Join(dir, "2026-11-17T130100.json")); err != nil || string(b) != written(13, runstatus.OutcomeSuccess) {
		t.Fatalf("written:\n%s %v", b, err)
	}
	if run := entryOf(t, a, "sheet").LastRun; run == nil || run.Origin != occurrence.StoredClock {
		t.Fatalf("run status: %+v", run)
	}
	if in := routines.Inputs(occurrence.At("sheet", occurrence.OnEvent, at(13)))["trigger"].(map[string]any); in["kind"] != "schedule" {
		t.Fatalf("the prompt's trigger: %+v", in)
	}
}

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
