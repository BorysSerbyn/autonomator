//go:build unix

package engine

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestTheToDoListOfAnEarlierVersionIsWhereItAllCameFromWhereverItWasCutOff(t *testing.T) {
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
			formerly(t, a.Layout.formerToDo("sheet"), ago(h), of)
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
		formerly(t, a.Layout.formerToDo("sheet"), ago(0), fields{"since": ago(0), "events": []any{came("waits", 0, "still")}})
		formerly(t, a.Layout.formerToDo("sheet"), ago(0).Add(time.Second), fields{"since": ago(0), "events": []any{came("its entry is gone", 0, "still")}})
		formerly(t, a.Layout.formerToDo("sheet"), ago(0).Add(2*time.Second), fields{"since": ago(0), "events": []any{occurrence.Observed{ID: "1", Type: "came", Stream: "gone", At: ago(0)}}})
		addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
		log := ok(streams.OpenLog(a.Layout.StreamLog("cal")))(t)
		must(t, log.WaitsAlsoFor(came("waits", 0, "still"), "sheet"))
		must(t, log.HasLinesOf("waits", "sheet"))
		addOnEvents(t, a, "hourly", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "true\n")
		formerly(t, a.Layout.formerToDo("hourly"), ago(2), fields{"since": ago(2), "time": ago(2)})
		addOnEvents(t, a, "edited", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "true\n")
		formerly(t, a.Layout.formerToDo("edited"), ago(1), fields{"since": ago(1), "time": ago(1).Add(-time.Minute)})
		writeFile(t, a.Layout.formerPlace("hourly"), string(ok(json.Marshal(fields{"clock": fields{"listening": fields{"schedule": "0 * * * *", "since": ago(1)}, "heard": ago(1)}}))(t)))
		addOnEvents(t, a, "expects", "program.yaml", recordingHook+"expect: {schedule: \"0 * * * *\", grace: 10m}\n", "true\n")
		missed := occurrence.Expectation{Schedule: "0 * * * *", Grace: 10 * time.Minute}.MissedEvent("cal", ago(6))
		formerly(t, a.Layout.formerToDo("expects"), ago(5), fields{"since": ago(5), "events": []any{missed}})
		writeFile(t, a.Layout.formerPlace("expects"), string(ok(json.Marshal(fields{"clock": fields{"expected": ago(3)}}))(t)))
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
		want := []string{occurrence.Key(ago(3000)) + " ", occurrence.Key(ago(10)) + " missed", "cal:kept failed", "cal:retried failed", occurrence.Key(ago(5)) + " missed", "gone:1 missed"}
		if !slices.Equal(gaps, want) {
			t.Errorf("its gaps: %q, want %q", gaps, want)
		}
		n := b.graph.automation("sheet")
		if c := n.catchingUp(); c == nil || c.Done != 1 || c.Left != 1 || c.Failed != 0 {
			t.Errorf("its catch-up: %+v", c)
		}
		for _, gap := range n.openGaps(time.Now()) {
			if gap.Key() == kept.Key() {
				if why, _, err := n.recall(gap); err != nil || why.Len() != 2 || len(why.Observed()[0].Data["notes"].(string)) != history.EventsCap {
					t.Errorf("its batch can't run again whole: %+v %v", why.Key(), err)
				}
			}
		}
		if !b.dismissedOf("sheet")["cal:dismissed"] {
			t.Error("what was dismissed isn't shown as dismissed")
		}
		var waits []string
		for _, why := range n.waits() {
			waits = append(waits, why.Key())
			if whole, unread := n.whole(why); len(unread) > 0 || whole.Observed()[0].Data["notes"] != "still" {
				t.Errorf("what waits isn't whole: %+v", whole.Observed())
			}
		}
		if slices.Sort(waits); !slices.Equal(waits, []string{"cal:its entry is gone", "cal:waits"}) {
			t.Errorf("what waits: %q", waits)
		}
		hourly := b.graph.automation("hourly")
		hourly.isAsOf(b, hour.Add(time.Minute))
		if owes := hourly.owes().times; len(owes) != 3 || !owes[0].Equal(ago(2)) || !owes[2].Equal(ago(0)) {
			t.Errorf("its times that wait: %v", owes)
		}
		if gaps := ok(asked(b).Gaps("edited", time.Now()))(t); len(gaps) != 1 || !gaps[0].At.Equal(ago(1).Add(-time.Minute)) {
			t.Errorf("a time that's none of its schedule's: %+v", gaps)
		}
		if waits := b.graph.automation("expects").waits(); len(waits) != 1 || waits[0].Key() != "cal:"+occurrence.Missed+":"+occurrence.Key(ago(6)) {
			t.Errorf("what nothing came for: %+v", waits)
		}
		for _, former := range []string{a.Layout.formerGaps(""), a.Layout.formerToDo(""), filepath.Dir(a.Layout.formerPlace(""))} {
			if exists(former) {
				t.Errorf("%s is still there", former)
			}
		}
	}
	whole := testApp(t)
	fill(t, whole)
	must(t, theToDoListIsGone(&App{Layout: whole.Layout}, nil))
	check(t, whole)

	cut := testApp(t)
	fill(t, cut)
	was := map[string]string{}
	for _, folder := range []string{cut.Layout.formerToDo(""), filepath.Dir(cut.Layout.formerPlace("")), cut.Layout.formerGaps("sheet"), cut.Layout.History(), filepath.Dir(cut.Layout.StateOf("automation:sheet"))} {
		_ = filepath.WalkDir(folder, func(path string, f fs.DirEntry, err error) error {
			if err == nil && !f.IsDir() {
				was[path] = mustRead(t, path)
			}
			return err
		})
	}
	must(t, theToDoListIsGone(&App{Layout: cut.Layout}, nil))
	for path, text := range was {
		waited := strings.HasPrefix(path, cut.Layout.formerToDo("")) && !strings.Contains(text, "gap")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if writeFile(t, path, text); !waited {
			for other, is := range was {
				if strings.HasPrefix(other, filepath.Dir(cut.Layout.formerPlace(""))) || strings.HasPrefix(other, cut.Layout.formerToDo("")) || strings.HasPrefix(other, cut.Layout.formerGaps("sheet")) {
					writeFile(t, other, is)
				}
			}
		}
		must(t, theToDoListIsGone(&App{Layout: cut.Layout}, nil))
		check(t, cut)
	}
}

func TestAnEventAnEarlierVersionWasStillHandingOnRunsForEachThatHearsItOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	names := []string{"took-it", "didnt-yet", "paused-since"}
	for _, name := range names {
		addOnEvents(t, a, name, "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	}
	now := time.Now()
	ev := event("1", "meeting.started", now)
	ev.Stream, ev.Data = "cal", map[string]any{"link": "it held this"}
	formerly(t, a.Layout.StreamLog("cal"), now, map[string]any{"event": ev.ID, "at": now, "handsOn": ev})
	for _, name := range []string{"took-it", "paused-since"} {
		formerly(t, a.Layout.formerToDo(name), now, map[string]any{"since": now, "events": []any{ev}})
	}
	setEnabled(t, a, "paused-since", false)
	a.graph.savedAtStop()
	must(t, theToDoListIsGone(&App{Layout: a.Layout}, nil))
	b := a.reloaded(t)
	startDaemon(t, b, names[0])
	for _, name := range names[:2] {
		waitOutcome(t, b, name, runstatus.OutcomeSuccess)
	}
	waitOutcome(t, b, "paused-since", runstatus.OutcomeStopped)
	waitUntil(t, "nothing waiting", func() bool { return len(stillWaiting(t, b, "cal")) == 0 })
	for _, name := range names[:2] {
		got := mustRead(t, filepath.Join(b.Layout.ProgramData(name), "got.jsonl"))
		if ran := gotEvents(b, name); !slices.Equal(ran, []string{"1"}) || !strings.Contains(got, "it held this") {
			t.Errorf("%s ran for %q: %s", name, ran, got)
		}
	}
}

func TestWhatCantBeConvertedIsTriedAgainWithoutRewritingWhatIsKept(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\n", "true\n")
	setEnabled(t, a, "sheet", true)
	a.graph.automation("sheet").isAsOf(a, time.Now())
	a.graph.savedAtStop()
	bad := []string{filepath.Join(a.Layout.formerToDo("sheet"), archive.Stamp(time.Now())+".json"), filepath.Join(a.Layout.formerGaps("notes"), archive.Stamp(time.Now().Add(-time.Hour))+".json")}
	for _, path := range bad {
		must(t, os.MkdirAll(filepath.Dir(path), 0o700))
		writeFile(t, path, "{")
	}
	must(t, atomicfile.Write(a.Layout.Migrated(), []byte(strconv.Itoa(len(migrations)-1))))
	state := a.Layout.StateOf(automationKey + "sheet")
	was := ok(os.Stat(state))(t)
	for range 2 {
		b := NewApp(a.Layout, a.Plugins.Secrets)
		must(t, b.converts())
		if now := ok(os.Stat(state))(t); !os.SameFile(was, now) || !now.ModTime().Equal(was.ModTime()) {
			t.Fatalf("its state was written again: %s", mustRead(t, state))
		}
		if left := a.Layout.leftUnconverted(); len(left) != 1 || !strings.Contains(left[0], bad[0]) || !strings.Contains(left[0], bad[1]) || !exists(bad[0]) || !exists(bad[1]) {
			t.Fatalf("what's left: %q", left)
		}
	}
	for i, path := range bad {
		must(t, os.Rename(path, filepath.Join(t.TempDir(), strconv.Itoa(i))))
	}
	must(t, NewApp(a.Layout, a.Plugins.Secrets).converts())
	if left := a.Layout.leftUnconverted(); len(left) > 0 {
		t.Fatalf("once they're moved out, there's still %q", left)
	}
}

func TestWhatWasTriedCutOffOrLeftWithoutItsContentIsConvertedAsWhatItIs(t *testing.T) {
	a := testApp(t)
	now := time.Now().Truncate(time.Second)
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	came := func(id, stream string, h int) occurrence.Observed {
		return occurrence.Observed{ID: id, Type: "started", Stream: stream, At: ago(h), Data: map[string]any{"notes": id}}
	}
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\neach-run: stands-alone\n", "true\n")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	runs := ok(history.Runs(a.Layout.History(), "sheet", archive.Keep[history.Entry]{}))(t)
	record := func(origin string, h int, ended bool, ev occurrence.Observed) string {
		run := runstatus.Run{StartedAt: ago(h), Outcome: runstatus.OutcomeRunning}
		if ended {
			run.FinishedAt, run.Outcome = new(ago(h).Add(time.Minute)), runstatus.OutcomeFailed
		}
		return ok(runs.Append(entryFor(occurrence.Of("sheet", origin, ev), run)))(t).ID
	}
	gap := func(ev occurrence.Observed, run string, ran bool) {
		ev.Data = nil
		g := map[string]any{"origin": occurrence.OnEvent, "outcome": "failed", "reason": "it broke", "run": run}
		if ev.ID != "its line is lost" {
			g["catchUp"] = map[string]any{"startedAt": ago(3), "ran": ran}
		}
		formerly(t, a.Layout.formerToDo("sheet"), ev.At, map[string]any{"since": ev.At, "events": []any{ev}, "gap": g})
	}
	tried, trying, left := came("tried", "cal", 9), came("trying", "cal", 8), came("not tried", "cal", 400)
	record(occurrence.OnEvent, 9, true, tried)
	gap(tried, record(occurrence.CatchUp, 2, true, tried), true)
	gap(trying, record(occurrence.OnEvent, 8, true, trying), false)
	record(occurrence.CatchUp, 1, false, trying)
	gap(left, record(occurrence.OnEvent, 400, true, left), false)
	record(occurrence.OnEvent, 1, false, came("cut off", "cal", 1))
	lost := record(occurrence.OnEvent, 7, true, came("its line is lost", "cal", 7))
	_, file, _ := strings.Cut(lost, "/")
	writeFile(t, filepath.Join(a.Layout.History(), "sheet", file+".json"), "{")
	gap(came("its line is lost", "cal", 7), lost, false)
	must(t, os.MkdirAll(a.Layout.StreamLog("deleted"), 0o700))
	formerly(t, a.Layout.formerToDo("sheet"), ago(0), map[string]any{"since": ago(0), "events": []any{came("waits", "deleted", 0)}})
	must(t, theToDoListIsGone(&App{Layout: a.Layout}, nil))
	b := a.reloaded(t)
	_ = b.graph.settle(t.Context())
	n := b.graph.automation("sheet")
	must(t, decidedNow(b, n.history(), n.history().endsWhatACrashCutOff))
	ok(asked(b).Gaps("sheet", time.Now()))(t)
	kept := map[string]error{}
	for _, gap := range n.openGaps(time.Now()) {
		why, _, err := n.recall(gap)
		if kept[gap.Key()] = err; err == nil && why.Observed()[0].Data["notes"] != why.Observed()[0].ID {
			t.Errorf("%s is caught up on without its content: %+v", gap.Key(), why.Observed())
		}
	}
	for key, want := range map[string]error{"cal:tried": nil, "cal:trying": nil, "cal:not tried": nil, "cal:cut off": nil, "deleted:waits": nil, "cal:its line is lost": errNotKept} {
		if err, open := kept[key]; !open || !errors.Is(err, want) {
			t.Errorf("%s: a gap %t, %v", key, open, err)
		}
	}
	if shown := ok(asked(b).Gaps("sheet", time.Now()))(t); !slices.ContainsFunc(shown, func(g runstatus.Gap) bool { return g.Run == lost }) {
		t.Errorf("the gap whose line couldn't be read isn't shown with its run %s: %+v", lost, shown)
	}
	var next []string
	for _, gap := range n.toCatchUpOn() {
		next = append(next, gap.Key())
	}
	if !slices.Equal(next, []string{"cal:not tried"}) {
		t.Errorf("still to catch up on: %q", next)
	}
}

func TestWhatADeletedAutomationStillHadToRunIsAGap(t *testing.T) {
	type fields = map[string]any
	hour := time.Now().Truncate(time.Hour)
	ago := func(h int) time.Time { return hour.Add(-time.Duration(h) * time.Hour) }
	missed := occurrence.Expectation{Schedule: "0 * * * *", Grace: 10 * time.Minute}.MissedEvent("cal", ago(6))
	for from, waits := range map[string]func(t *testing.T, a *App){
		"an earlier version": func(t *testing.T, a *App) {
			formerly(t, a.Layout.formerToDo("expects"), ago(5), fields{"since": ago(5), "events": []any{missed}})
			writeFile(t, a.Layout.formerPlace("expects"), string(ok(json.Marshal(fields{"clock": fields{"expected": ago(3)}}))(t)))
			formerly(t, a.Layout.formerToDo("hourly"), ago(2), fields{"since": ago(2), "time": ago(2)})
			writeFile(t, a.Layout.formerPlace("hourly"), string(ok(json.Marshal(fields{"clock": fields{"listening": fields{"schedule": "0 * * * *", "since": ago(3)}, "heard": ago(2)}}))(t)))
		},
		"this one": func(t *testing.T, a *App) {
			must(t, editsState(a.Layout, "expects", "clock", func(p occurrence.Place) occurrence.Place { p.StillOwesThatNothingCame(missed); return p }))
			must(t, editsState(a.Layout, "hourly", "clock", func(occurrence.Place) occurrence.Place {
				return occurrence.Place{Listening: &occurrence.Listening{Schedule: "0 * * * *", Since: ago(3)}, UpTo: ago(2)}
			}))
		},
	} {
		t.Run(from, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "expects", "program.yaml", recordingHook+"expect: {schedule: \"0 * * * *\", grace: 10m}\neach-run: stands-alone\n", "true\n")
			addOnEvents(t, a, "hourly", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\neach-run: stands-alone\n", "true\n")
			a.graph.savedAtStop()
			waits(t, a)
			deleted := filepath.Join(t.TempDir(), "deleted")
			must(t, os.Rename(a.Layout.Automations(), deleted))
			must(t, os.MkdirAll(a.Layout.Automations(), 0o700))
			must(t, theToDoListIsGone(&App{Layout: a.Layout}, nil))
			b := a.reloaded(t)
			tick := ticksOn(t, pipelineOf(t, b))
			still := map[string]string{"expects": missed.Key(), "hourly": occurrence.Key(ago(2))}
			for name := range still {
				waitUntil(t, "a line of "+name, func() bool {
					tick(time.Now())
					return len(ok(history.List(b.Layout.History(), history.Filter{Hook: name}))(t)) > 0
				})
			}
			must(t, os.Remove(a.Layout.Automations()))
			must(t, os.Rename(deleted, a.Layout.Automations()))
			must(t, b.graph.settle(t.Context()))
			for name, want := range still {
				b.graph.automation(name).history().looksForItsGaps(t.Context())
				gaps := ok(asked(b).Gaps(name, time.Now()))(t)
				if len(gaps) != 1 || gaps[0].Occurrence != want || !strings.Contains(gaps[0].Reason, "it was deleted") {
					t.Errorf("once %s is back, its gaps are %+v, want one of %s", name, gaps, want)
				}
			}
			if exists(filepath.Dir(a.Layout.formerPlace(""))) {
				t.Error("where it was on the clock is still there")
			}
		})
	}
}
