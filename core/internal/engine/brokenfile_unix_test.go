//go:build unix

package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestATimeThatComesWhileItsFileIsBrokenIsMissedLikeAnyOther(t *testing.T) {
	for what, c := range map[string]struct {
		staleness, edit string
		restarts        bool
		newest          string
	}{
		"it's as it was":                      {staleness: "100h", newest: "success"},
		"it's as it was, after a restart":     {staleness: "100h", restarts: true, newest: "success"},
		"it's as it was, but it's too late":   {staleness: "1ms", newest: "past the staleness window"},
		"it's another than the one I trusted": {staleness: "100h", edit: "description: mended\n", newest: "success"},
	} {
		t.Run(what, func(t *testing.T) {
			on := runsHourly(t, strings.Replace(hourly, "100h", c.staleness, 1))
			on.goes()
			on.at(hoursAgo(5).Add(-time.Minute))
			file := Hooks.file(on.a.Layout, "sheet")
			becomes := func(source string) {
				writeFile(t, file, source)
				must(t, on.a.graph.settle(t.Context()))
			}
			whole := mustRead(t, file)
			becomes("executable: [\n")
			on.at(hoursAgo(2).Add(time.Minute))
			if c.restarts {
				on.dies()
			}
			on.at(time.Now())
			on.at(time.Now())
			if runs := timesOf(t, on.a, "sheet"); len(runs) != 0 {
				t.Fatalf("on record while its file is broken: %q", runs)
			}
			becomes(whole + c.edit)
			if c.edit != "" {
				on.at(time.Now())
				on.at(time.Now())
				if runs := timesOf(t, on.a, "sheet"); len(runs) != 0 {
					t.Fatalf("on record before I trust it again: %q", runs)
				}
				must(t, on.a.TrustNow("sheet"))
			}
			for range 2 {
				on.at(time.Now())
				on.p.a.graph.Going.Wait()
			}
			var newest string
			var older []string
			for _, r := range slices.Backward(ok(history.List(on.a.Layout.History(), history.Filter{Hook: "sheet"}))(t)) {
				if r.For.Equal(hoursAgo(0)) {
					newest = string(r.Outcome) + ": " + r.Reason
				} else {
					older = append(older, r.For.Local().Format("15"))
				}
			}
			if !strings.Contains(newest, c.newest) || strings.Join(older, " ") != hours(5, 4, 3, 2, 1) {
				t.Fatalf("on record for its newest time %q, want %q, and for older ones %q", newest, c.newest, older)
			}
		})
	}
}

func TestAnotherScheduleCountsFromItsEditThoughItWaitsForTrust(t *testing.T) {
	on := runsHourly(t, hourly)
	on.goes()
	on.at(hoursAgo(1).Add(-time.Minute))
	file := Hooks.file(on.a.Layout, "sheet")
	writeFile(t, file, strings.Replace(mustRead(t, file), "0 * * * *", "30 * * * *", 1))
	must(t, on.a.graph.settle(t.Context()))
	edited := time.Now()
	on.at(edited)
	on.at(edited.Add(time.Hour))
	must(t, on.a.TrustNow("sheet"))
	on.at(edited.Add(time.Hour + time.Second))
	on.p.a.graph.Going.Wait()
	runs := ok(history.List(on.a.Layout.History(), history.Filter{Hook: "sheet"}))(t)
	worked := slices.DeleteFunc(slices.Clone(runs), func(r history.Summary) bool { return r.Outcome != runstatus.OutcomeSuccess })
	if len(worked) != 1 || worked[0].For.Minute() != 30 || slices.ContainsFunc(runs, func(r history.Summary) bool { return r.For.Minute() == 0 && r.For.After(edited) }) {
		t.Fatalf("on record: %+v", runs)
	}
}
