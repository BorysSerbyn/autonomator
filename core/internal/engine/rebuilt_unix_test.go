//go:build unix

package engine

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func ticksOf(t *testing.T, a *App) func(time.Time) {
	p := newPipeline(context.Background(), a)
	return func(now time.Time) {
		t.Helper()
		ps := loaded(a).plan(now)
		p.hold(ps)
		p.tick(context.Background(), ps)
		p.disp.Wait()
	}
}

func timesOf(t *testing.T, a *App, name string) []string {
	t.Helper()
	runs, err := history.List(a.Layout.History(), history.Filter{Hook: name})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range slices.Backward(runs) {
		out = append(out, r.For.Local().Format("15:04 ")+string(r.Outcome))
	}
	return out
}

func TestARestartMissesWhatCameDueWhileItWasDownAndNothingTwice(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"20 * * * *\"\nautonomator.staleness: 1m\nautonomator.each-run: stands-alone\n")
	day := time.Now().AddDate(0, 0, -1)
	at := func(h, m int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, time.Local) }
	tick := ticksOf(t, a)
	tick(at(9, 0))
	tick(at(9, 40))
	a = a.reloaded(t)
	tick = ticksOf(t, a)
	tick(at(12, 40))
	tick(at(12, 41))
	if got, want := timesOf(t, a, "sheet"), []string{"09:20 missed", "12:20 missed"}; !slices.Equal(got, want) {
		t.Fatalf("runs %q, want %q", got, want)
	}
	var gaps []string
	for _, g := range ok(a.Gaps("sheet", time.Now()))(t) {
		gaps = append(gaps, g.At.Local().Format("15:04"))
	}
	if want := []string{"09:20", "10:20", "11:20", "12:20"}; !slices.Equal(gaps, want) {
		t.Fatalf("gaps %q, want %q", gaps, want)
	}

	filed := ok(ok(a.runsOf("sheet"))(t).Listed())(t)
	var ids []string
	for _, f := range filed {
		ids = append(ids, f.ID)
	}
	if err := a.change(&runsDropped{Drops: map[string][]string{"sheet": ids}}); err != nil {
		t.Fatal(err)
	}
	a = a.reloaded(t)
	ticksOf(t, a)(at(12, 45))
	if got := timesOf(t, a, "sheet"); len(got) != 0 {
		t.Fatalf("a time whose run is no longer kept came due again: %q", got)
	}
}

func TestWhatITurnedOnAgainDoesntMissWhatCameWhileItWasPaused(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"20 * * * *\"\nautonomator.staleness: 1m\n")
	at := time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local)
	ticksOf(t, a)(at)
	setEnabled(t, a, "sheet", false)
	ticksOf(t, a)(at.Add(time.Minute))
	a = a.reloaded(t)
	tick := ticksOf(t, a)
	tick(at.Add(3 * time.Hour))
	setEnabled(t, a, "sheet", true)
	tick(at.Add(3*time.Hour + time.Minute))
	a = a.reloaded(t)
	ticksOf(t, a)(at.Add(3*time.Hour + 40*time.Minute))
	if got, want := timesOf(t, a, "sheet"), []string{"12:20 missed"}; !slices.Equal(got, want) {
		t.Fatalf("runs %q, want %q", got, want)
	}
}

func TestWhatIWasToldIsRedIsKeptByItsNotification(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	tell := func(red bool) {
		t.Helper()
		n := reporters.Notice{Notification: notifications.Notification{Source: notifications.SourceSystem, Title: "sheet"}, About: "automation:sheet", Red: red}
		if err := a.graph.loop.submit(&reporting, Changes{Notifications: []Notification{{Notice: n}}}); err != nil {
			t.Fatal(err)
		}
		for _, n := range a.graph.notifyTool().notices().Kept() {
			if err := a.change(&delivered{IDs: []string{n.ID}, At: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
	}
	old := func() int { return len(ok(a.graph.agedNotices(0, time.Now().Add(time.Hour)))(t)) }
	tell(true)
	a = a.reloaded(t)
	if red := toldRed(a.graph); !slices.Equal(red, []string{"automation:sheet"}) || old() != 0 {
		t.Fatalf("after a restart: told red %q, %d of its notifications past keeping", red, old())
	}
	tell(false)
	a = a.reloaded(t)
	if red := toldRed(a.graph); len(red) != 0 || old() != 2 {
		t.Fatalf("after it recovered: told red %q, %d notifications past keeping", red, old())
	}
}

func TestNothingIsSavedWhileNothingHappens(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	addOnEvents(t, a, "quiet", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: pings}\nexpect: {schedule: \"0 3 * * *\", grace: 1h}\n", "true\n")
	setEnabled(t, a, "quiet", false)
	cal := addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n").Name()
	tick := ticksOf(t, a)
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.Local)
	saved := func() map[string]string {
		t.Helper()
		files := map[string]string{}
		_ = filepath.WalkDir(a.Layout.Data(), func(path string, d fs.DirEntry, err error) error {
			if name := filepath.Base(path); err == nil && !d.IsDir() && (name == "state.json" || strings.Contains(path, "/state/")) {
				files[path] = string(ok(os.ReadFile(path))(t))
			}
			return nil
		})
		return files
	}
	happening := func(i int) {
		now = now.Add(30 * time.Second)
		tick(now)
		for _, r := range []*streamReading{
			{Name: cal, Read: streams.Read{At: now, Polled: true}},
			{Name: watchingTheStatus, Read: streams.Read{At: now, Events: []occurrence.Observed{{ID: fmt.Sprint(i), At: now}}}},
		} {
			if err := a.graph.loop.apply(r); err != nil {
				t.Fatal(err)
			}
		}
	}
	happening(0)
	before := saved()
	for i := range 3 {
		happening(i + 1)
	}
	if after := saved(); len(before) == 0 || !maps.Equal(before, after) {
		t.Fatalf("saved %v, then %v", before, after)
	}
}

func TestWhatStateHeldThatIsRecordedElsewhereMovesThere(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"backup", "sheet"} {
		trustedProgram(t, a, name, "schedule: \"0 2 * * *\"\n", "true\n")
	}
	ticked, told := time.Now().Add(-6*time.Hour).Truncate(time.Second), time.Now().Add(-2*time.Hour).Truncate(time.Second)
	due := ticked.Add(-time.Hour)
	recordRan(t, a, "sheet", runstatus.Run{Origin: occurrence.StoredClock, For: &due, StartedAt: due, Outcome: runstatus.OutcomeRunning})
	earlier := ok(archive.Open(a.Layout.Notices(), archive.Keep[notifications.Notification]{}))(t)
	for i, n := range []notifications.Notification{
		{Title: "backup failed", Target: runstatus.Target{Hook: "backup"}},
		{Title: "backup recovered", Target: runstatus.Target{Hook: "backup"}},
		{Title: "backup failed again", Target: runstatus.Target{Hook: "backup"}},
	} {
		n.Source, n.At = notifications.SourceSystem, told.Add(time.Duration(i)*time.Minute)
		n.DeliveredAt = &n.At
		if _, err := earlier.Append(n); err != nil {
			t.Fatal(err)
		}
	}
	formerState(t, a, "", map[string]string{
		"stream:the clock":                  fmt.Sprintf(`{"ticked": %q}`, ticked.Format(time.RFC3339)),
		"reporter:notify of status changes": `{"told": ["automation:backup", "plugin:cal"]}`,
		"stream:watch for wakes":            `{"read": {"lastEventAt": "2026-12-01T09:00:00Z"}}`,
		"stream:app-events":                 `{"read": {"cursor": "c"}}`,
	})
	a = beforeStateFiles(t, a)
	for range 2 {
		for name, since := range map[string]time.Time{"backup": ticked, "sheet": due} {
			if l := a.graph.automation(name).marked().Listening; l == nil || !l.Since.Equal(since) {
				t.Fatalf("%s listens from %+v, want %s", name, l, since)
			}
		}
		red := toldRed(a.graph)
		slices.Sort(red)
		if !slices.Equal(red, []string{"automation:backup", "plugin:cal"}) {
			t.Fatalf("told red: %q", red)
		}
		var titles []string
		for _, n := range a.graph.notifyTool().notices().Kept() {
			if n.DeliveredAt == nil {
				t.Fatalf("%q would be told again", n.Title)
			}
			if n.StillRed || n.About != "" {
				titles = append(titles, n.Title+": "+n.About)
			}
		}
		if want := []string{"backup failed again: automation:backup", "cal is still red: plugin:cal"}; !slices.Equal(titles, want) {
			t.Fatalf("what they're about: %q, want %q", titles, want)
		}
		raw := string(ok(os.ReadFile(a.Layout.State()))(t))
		for _, gone := range []string{"the clock", "notify of", "watch for wakes"} {
			if strings.Contains(raw, gone) {
				t.Errorf("state.json still has %s: %s", gone, raw)
			}
		}
		if a.graph.streamRead("app-events").Cursor != "c" || len(a.Layout.LeftAsIs()) != 0 {
			t.Fatalf("app-events: %+v, left %q", a.graph.streamRead("app-events"), a.Layout.LeftAsIs())
		}
		a = a.reloaded(t)
	}
}
