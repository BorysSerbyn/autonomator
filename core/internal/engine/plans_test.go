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
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func planFixture(t *testing.T) (a *App, now time.Time) {
	t.Helper()
	a = testApp(t)
	now = time.Date(2026, 11, 18, 12, 30, 0, 0, time.Local)
	at := func(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.Local) }
	record := func(occ occurrence.Actual, outcome runstatus.Outcome) {
		t.Helper()
		started := time.Now()
		recordRun(a, occ, runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: outcome})
	}

	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.each-run: stands-alone\n")
	ticked(t, a, "sheet", at(17, 6).Add(-time.Minute))
	ticked(t, a, "sheet", at(17, 15).Add(30*time.Second))
	setEnabled(t, a, "sheet", false)
	ticked(t, a, "sheet", at(17, 15).Add(time.Minute))
	ticked(t, a, "sheet", at(17, 18).Add(30*time.Second))
	setEnabled(t, a, "sheet", true)
	a.graph.automation("sheet").isOnSinceTheLastTick(t, a)
	ticked(t, a, "sheet", at(17, 18).Add(time.Minute))
	ticked(t, a, "sheet", now)
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 7)), runstatus.OutcomeFailed)
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 8)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.OnEvent, at(17, 9)), runstatus.OutcomeStopped)
	record(occurrence.At("sheet", occurrence.OnEvent, at(18, 10)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.CatchUp, at(17, 20)), runstatus.OutcomeSuccess)
	record(occurrence.At("sheet", occurrence.OnEvent, at(18, 11)), runstatus.OutcomeFailed)
	x, err := a.InstalledAutomation("sheet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).Dismiss(x.Name(), occurrence.Key(at(17, 21)), false, now); err != nil {
		t.Fatal(err)
	}

	writePrompt(t, a, "daily", "autonomator.schedule: \"0 9 * * 1-5\"\nautonomator.staleness: 1h\nautonomator.each-run: stands-alone\n")
	ticked(t, a, "daily", at(1, 0))
	ticked(t, a, "daily", now)
	record(occurrence.At("daily", occurrence.OnEvent, at(16, 9)), runstatus.OutcomeSuccess)

	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addOnEvents(t, a, "on-cal", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\neach-run: stands-alone\n", "true\n")
	for i, o := range []runstatus.Outcome{runstatus.OutcomeMissed, runstatus.OutcomeFailed, runstatus.OutcomeSuccess, runstatus.OutcomeMissed} {
		ev := occurrence.Observed{ID: fmt.Sprintf("e%d", i), Type: "meeting", Stream: "cal", At: at(17, 10+i)}
		record(occurrence.Of("on-cal", occurrence.OnEvent, ev), o)
	}
	return a, now
}

func planText(t *testing.T, a *App, name string, now time.Time) string {
	t.Helper()
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := asked(a).Gaps(x.Name(), now)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := asked(a).PlanCatchUp(x.Name(), Backfill{}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	take, left := plan.Take, plan.Left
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
	for _, name := range []string{"sheet", "daily", "on-cal"} {
		fmt.Fprintf(&got, "%s\n%s", name, planText(t, a, name, now))
	}
	if want := wantPlans; got.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", got.String(), want)
	}
}

func TestRecordsFromBeforeOriginsStillMatch(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 2h\nautonomator.each-run: stands-alone\n")
	y := time.Now().UTC().AddDate(0, 0, -1)
	at := func(h int) time.Time { return time.Date(y.Year(), y.Month(), y.Day(), h, 0, 0, 0, time.UTC) }
	day := at(0).Format("2006-01-02")
	written := func(h int, outcome runstatus.Outcome) string {
		return fmt.Sprintf(`{
  "id": "sheet/%[3]sT%[1]d0100",
  "routine": "sheet",
  "origin": "schedule",
  "occurrenceId": "schedule:%[3]sT%[1]d:00:00",
  "for": "%[3]sT%[1]d:00:00Z",
  "occurrence": "%[3]sT%[1]d:00:00Z",
  "startedAt": "%[3]sT%[1]d:01:00Z",
  "finishedAt": "%[3]sT%[1]d:01:00Z",
  "outcome": "%[2]s"
}`, h, outcome, day)
	}
	dir := filepath.Join(a.Layout.History(), "sheet")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for h, o := range map[int]runstatus.Outcome{10: runstatus.OutcomeSuccess, 11: runstatus.OutcomeFailed, 12: runstatus.OutcomeMissed} {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%sT%d0100.json", day, h)), []byte(written(h, o)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, a.Layout.in("scheduler-state.json"), fmt.Sprintf(`{"version": 2, "ticked": %q, "on": {"sheet": {"schedule": "0 * * * *", "since": %q}}}`,
		at(13).Add(30*time.Minute).Format(time.RFC3339), at(9).Add(-time.Minute).Format(time.RFC3339)))
	n := loaded(a)
	sets(n, func(w state.Write) { n.automation("sheet").history().gapsFrom.Store(w, nil) })
	if err := gapsAndSpendFromHistory(a, nil); err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{10, 12} {
		recordMissed(a, occurrence.At("sheet", occurrence.OnEvent, at(h)), droppedRun(nil, "not run"))
	}
	if runs, err := history.List(a.Layout.History(), history.Filter{Hook: "sheet"}); err != nil || len(runs) != 5 {
		t.Fatalf("recorded again: %+v %v", runs, err)
	}
	gaps := fmt.Sprintf("%s/schedule/missed %s/schedule/failed %s/schedule/missed %s/schedule/missed",
		at(9).Local().Format("01-02T15"), at(11).Local().Format("01-02T15"), at(12).Local().Format("01-02T15"), at(13).Local().Format("01-02T15"))
	if got := planText(t, a, "sheet", at(13).Add(30*time.Minute)); got != "gaps: "+gaps+"\ntake: "+gaps+"\nleft: 0\n" {
		t.Fatalf("plan:\n%s", got)
	}
	started := at(13).Add(time.Minute)
	recordRun(a, occurrence.At("sheet", occurrence.OnEvent, at(13)), runstatus.Run{StartedAt: started, FinishedAt: &started, Outcome: runstatus.OutcomeSuccess})
	if b, err := os.ReadFile(filepath.Join(dir, day+"T130100Z.json")); err != nil || string(b) != strings.NewReplacer("T130100", "T130100Z", `"success"`, "\"success\",\n  \"standsAlone\": true").Replace(written(13, runstatus.OutcomeSuccess)) {
		t.Fatalf("written:\n%s %v", b, err)
	}
	if run := entryOf(t, a, "sheet").LastRun; run == nil || run.Origin != occurrence.StoredClock {
		t.Fatalf("run status: %+v", run)
	}
	if in := prompts.Inputs(occurrence.At("sheet", occurrence.OnEvent, at(13)))["trigger"].(map[string]any); in["kind"] != "schedule" {
		t.Fatalf("the prompt's trigger: %+v", in)
	}
}

const wantPlans = `sheet
gaps: 11-17T06/schedule/missed 11-17T07/schedule/failed 11-17T09/schedule/stopped 11-17T10/schedule/missed 11-17T11/schedule/missed 11-17T12/schedule/missed 11-17T13/schedule/missed 11-17T14/schedule/missed 11-17T15/schedule/missed 11-17T19/schedule/missed 11-17T22/schedule/missed 11-17T23/schedule/missed 11-18T00/schedule/missed 11-18T01/schedule/missed 11-18T02/schedule/missed 11-18T03/schedule/missed 11-18T04/schedule/missed 11-18T05/schedule/missed 11-18T06/schedule/missed 11-18T07/schedule/missed 11-18T08/schedule/missed 11-18T09/schedule/missed 11-18T11/schedule/failed 11-18T12/schedule/missed
take: 11-17T06/schedule/missed 11-17T07/schedule/failed 11-17T09/schedule/stopped 11-17T10/schedule/missed 11-17T11/schedule/missed 11-17T12/schedule/missed 11-17T13/schedule/missed 11-17T14/schedule/missed 11-17T15/schedule/missed 11-17T19/schedule/missed 11-17T22/schedule/missed 11-17T23/schedule/missed 11-18T00/schedule/missed 11-18T01/schedule/missed 11-18T02/schedule/missed 11-18T03/schedule/missed 11-18T04/schedule/missed 11-18T05/schedule/missed 11-18T06/schedule/missed 11-18T07/schedule/missed
left: 4
daily
gaps: 11-05T09/schedule/missed 11-06T09/schedule/missed 11-09T09/schedule/missed 11-10T09/schedule/missed 11-11T09/schedule/missed 11-12T09/schedule/missed 11-13T09/schedule/missed 11-17T09/schedule/missed 11-18T09/schedule/missed
take: 11-05T09/schedule/missed 11-06T09/schedule/missed 11-09T09/schedule/missed 11-10T09/schedule/missed 11-11T09/schedule/missed 11-12T09/schedule/missed 11-13T09/schedule/missed 11-17T09/schedule/missed 11-18T09/schedule/missed
left: 0
on-cal
gaps: 11-17T10/event/missed 11-17T11/event/failed 11-17T13/event/missed
take: 11-17T10/event/missed 11-17T11/event/failed 11-17T13/event/missed
left: 0
`
