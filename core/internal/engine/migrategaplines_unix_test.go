//go:build unix

package engine

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheGapsOfAnEarlierVersionAreLinesWhereverItWasCutOff(t *testing.T) {
	hour := time.Now().Truncate(time.Hour)
	ago := func(h int) time.Time { return hour.Add(-time.Duration(h) * time.Hour) }
	came := func(id string, h int, notes string) occurrence.Observed {
		return occurrence.Observed{ID: id, Type: "started", Stream: "cal", At: ago(h), Data: map[string]any{"notes": notes}}
	}
	named := func(evs ...occurrence.Observed) (names []map[string]any) {
		for _, ev := range evs {
			names = append(names, map[string]any{"id": ev.ID, "stream": ev.Stream, "at": ev.At})
		}
		return names
	}
	lost, kept, retried := came("lost", 9, strings.Repeat("x", history.EventsCap)), came("kept", 8, "small"), came("retried", 7, "again")
	type fields = map[string]any
	fill := func(t *testing.T, a *App) {
		addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\neach-run: stands-alone\n", "true\n")
		runs := ok(history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{}))(t)
		record := func(origin string, h int, outcome runstatus.Outcome, evs ...occurrence.Observed) string {
			e := entryFor(occurrence.Of("sheet", origin, evs...), runstatus.Run{StartedAt: ago(h), FinishedAt: new(ago(h).Add(time.Minute)), Outcome: outcome, Reason: "it broke"})
			return ok(runs.Append(e))(t).ID
		}
		gap := func(h int, origin string, more fields, of fields) {
			g := fields{"origin": origin, "outcome": "missed", "reason": "not run"}
			for k, v := range more {
				g[k] = v
			}
			of["since"], of["gap"] = ago(h), g
			formerly(t, a.Layout.ToDo("sheet"), ago(h), of)
		}
		failed := func(run string) fields { return fields{"outcome": "failed", "reason": "it broke", "run": run} }
		batch := record(occurrence.OnEvent, 8, runstatus.OutcomeFailed, lost, kept)
		gap(8, occurrence.OnEvent, failed(batch), fields{"events": []any{lost, named(kept)[0]}})
		record(occurrence.OnEvent, 7, runstatus.OutcomeFailed, retried)
		again := record(occurrence.CatchUp, 2, runstatus.OutcomeFailed, retried)
		gap(7, occurrence.OnEvent, failed(again), fields{"events": named(retried)})
		asked := ago(3)
		worked := record(occurrence.CatchUp, 3, runstatus.OutcomeSuccess, came("worked", 6, "it works"))
		gap(6, occurrence.OnEvent, fields{"run": worked, "closed": ago(3), "catchUp": fields{"startedAt": asked, "ran": true}}, fields{"events": named(came("worked", 6, ""))})
		gap(5, occurrence.StoredClock, fields{"catchUp": fields{"startedAt": asked}}, fields{"time": ago(5)})
		gap(4, occurrence.StoredClock, fields{"closed": ago(1), "dismissed": true}, fields{"time": ago(4)})
		dismissed := record(occurrence.OnEvent, 1, runstatus.OutcomeFailed, came("dismissed", 1, "never mind"))
		gap(1, occurrence.OnEvent, fields{"run": dismissed, "closed": ago(0), "dismissed": true}, fields{"events": named(came("dismissed", 1, ""))})
		gap(3000, occurrence.Backfill, fields{"outcome": "", "reason": "not run yet"}, fields{"time": ago(3000)})
		formerly(t, a.Layout.ToDo("sheet"), ago(0), fields{"since": ago(0), "events": []any{came("waits", 0, "still")}})
		formerly(t, a.Layout.formerGaps("sheet"), ago(10), fields{"occurrence": occurrence.Key(ago(10)), "at": ago(10), "origin": "schedule", "outcome": "missed", "reason": "not run"})
		record(occurrence.OnEvent, 12, runstatus.OutcomeFailed, came("of before each counted", 12, "old"))
	}
	check := func(t *testing.T, a *App) {
		t.Helper()
		b := a.reloaded(t)
		_ = b.graph.settle(t.Context())
		var gaps []string
		for _, g := range ok(asked(b).Gaps("sheet", time.Now()))(t) {
			gaps = append(gaps, g.Occurrence+" "+string(g.Outcome))
		}
		want := []string{occurrence.Key(ago(3000)) + " ", occurrence.Key(ago(10)) + " missed", "cal:kept failed", "cal:retried failed", occurrence.Key(ago(5)) + " missed"}
		if !slices.Equal(gaps, want) {
			t.Errorf("its gaps: %q, want %q", gaps, want)
		}
		n := b.graph.automation("sheet")
		if c := n.catchingUp(); c == nil || c.Done != 1 || c.Left != 1 || c.Failed != 0 {
			t.Errorf("its catch-up: %+v", c)
		}
		for _, gap := range n.openGaps(time.Now()) {
			if gap.Key() == kept.Key() {
				if why, err := n.recall(gapToRun{openGap: gap}); err != nil || why.Len() != 2 || len(why.Observed()[0].Data["notes"].(string)) != history.EventsCap {
					t.Errorf("its batch can't run again whole: %+v %v", why.Key(), err)
				}
			}
		}
		if !b.dismissedOf("sheet")["cal:dismissed"] {
			t.Error("what was dismissed isn't shown as dismissed")
		}
		if waits := whatWaits(t, a, "sheet"); !slices.Equal(waits, []string{"cal:waits"}) || exists(a.Layout.formerGaps("")) {
			t.Errorf("what waits: %q, and the former folder is still there: %v", waits, exists(a.Layout.formerGaps("")))
		}
	}
	whole := testApp(t)
	fill(t, whole)
	must(t, aGapIsALine(whole, nil))
	check(t, whole)

	cut := testApp(t)
	fill(t, cut)
	was := map[string]string{}
	for _, folder := range []string{cut.Layout.ToDo("sheet"), cut.Layout.formerGaps("sheet"), cut.Layout.History(), filepath.Dir(cut.Layout.StateOf("automation:sheet"))} {
		_ = filepath.WalkDir(folder, func(path string, f fs.DirEntry, err error) error {
			if err == nil && !f.IsDir() {
				was[path] = mustRead(t, path)
			}
			return err
		})
	}
	must(t, aGapIsALine(cut, nil))
	for path, text := range was {
		waited := strings.HasPrefix(path, cut.Layout.ToDo("sheet")) && !strings.Contains(text, "gap")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if writeFile(t, path, text); !waited {
			for other, is := range was {
				if strings.HasPrefix(other, cut.Layout.ToDo("sheet")) || strings.HasPrefix(other, cut.Layout.formerGaps("sheet")) {
					writeFile(t, other, is)
				}
			}
		}
		must(t, aGapIsALine(cut, nil))
		check(t, cut)
	}
}
