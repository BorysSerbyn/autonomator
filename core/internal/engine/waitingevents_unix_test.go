//go:build unix

package engine

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func whatACrashLeaves(t *testing.T, a *App) *App {
	t.Helper()
	var left string
	waitUntil(t, "a copy of the data folder", func() (copied bool) {
		left = t.TempDir()
		a.graph.state.Between(func() { copied = os.CopyFS(left, os.DirFS(a.Layout.Data())) == nil })
		return copied
	})
	return NewApp(LayoutOf(filepath.Join(left, filepath.Base(a.Layout.Config()))), a.Plugins.Secrets)
}

func startedAgain(t *testing.T, b *App, hook string) {
	t.Helper()
	startDaemon(t, b, hook)
	waitUntil(t, "nothing waiting for its turn", func() bool {
		return len(b.graph.automation(hook).waits()) == 0 && !b.graph.runsOrWillRun(hook)
	})
}

func ranFor(t *testing.T, a *App, hook string) (outcomes map[runstatus.Outcome]int, events []string) {
	t.Helper()
	outcomes = map[runstatus.Outcome]int{}
	for _, r := range ok(history.List(a.Layout.History(), history.Filter{Hook: hook}))(t) {
		outcomes[r.Outcome]++
		for _, ev := range ok(a.runEntry(r.ID))(t).Events {
			events = append(events, ev.ID)
		}
	}
	slices.Sort(events)
	return outcomes, events
}

func TestACatchUpThatWasOverAtACrashIsToldOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	missedAt(t, a, "open-meet", hoursAgo(3))
	must(t, a.change(&catchUpRequested{Name: "open-meet", At: time.Now()}))
	now := time.Now()
	n := a.graph.automation("open-meet")
	caughtUp := entryFor(n.toCatchUpOn()[0].occurrence("open-meet"), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess})
	caughtUp.AskedAt = &n.toldOfGaps().CatchUp.Asked
	must(t, ends(a, caughtUp, "open-meet"))
	b := whatACrashLeaves(t, a)
	startedAgain(t, b, "open-meet")
	waitUntil(t, "its catch-up over", func() bool { return !b.graph.automation("open-meet").catchesUp() })
	if got := gotEvents(b, "open-meet"); len(got) != 0 {
		t.Fatalf("it ran for %v", got)
	}
	timesToldItsOver := func() (times int) {
		for _, n := range notificationsOf(t, b) {
			if n.Title == "open-meet: Caught up 1 of 1" {
				times++
			}
		}
		return times
	}
	waitUntil(t, "told that the catch-up is over", func() bool { return timesToldItsOver() > 0 })
	if times := timesToldItsOver(); times != 1 {
		t.Fatalf("told %d times that the catch-up is over", times)
	}
}

var awayFor = map[string]func(t *testing.T, a *App) (back func()){
	"unreadable": func(t *testing.T, a *App) func() { return unreadable(t, a, Hooks) },
	"missing": func(t *testing.T, a *App) func() {
		folder := a.Layout.Automations()
		must(t, os.Rename(folder, folder+".aside"))
		return func() { must(t, os.Rename(folder+".aside", folder)) }
	},
}

func TestThatNothingCameRunsOnceThoughTheAutomationsWereAwayAtALaterStart(t *testing.T) {
	opened := time.Now().Truncate(time.Minute).Add(-40 * time.Minute)
	hourly := fmt.Sprintf("%d * * * *", opened.Minute())
	missed := occurrence.Expectation{Schedule: occurrence.Schedule(hourly), Grace: 10 * time.Minute}.MissedEvent("cal", opened)
	ways := maps.Clone(awayFor)
	ways["empty"] = func(t *testing.T, a *App) func() {
		back := awayFor["missing"](t, a)
		must(t, os.Mkdir(a.Layout.Automations(), 0o700))
		return func() {
			must(t, os.Remove(a.Layout.Automations()))
			back()
		}
	}
	for how, away := range ways {
		for _, ranBefore := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, it ran before: %t", how, ranBefore), func(t *testing.T) {
				a := testApp(t)
				addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
				addOnEvents(t, a, "expects", "program.yaml", recordingHook+"expect: {schedule: \""+hourly+"\", grace: 10m}\nstaleness: 2h\neach-run: stands-alone\n", "cat >> got.jsonl\n")
				wasOnSince(t, a, "expects", opened.Add(-time.Minute))
				if ranBefore {
					recordRun(a, occurrence.Of("expects", occurrence.OnEvent, missed), runstatus.Run{StartedAt: time.Now(), FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeSuccess})
				}
				a.graph.savedAtStop()
				writeFile(t, a.Layout.Migrated(), strconv.Itoa(len(migrations)))
				ticks := func(b *App) {
					tick := ticksOn(t, pipelineOf(t, b))
					for i := range 24 {
						tick(time.Now().Add(time.Duration(i-24) * occurrence.TickEvery))
						time.Sleep(10 * time.Millisecond)
					}
					waitUntil(t, "nothing running", func() bool { return !b.graph.runsOrWillRun("expects") })
				}
				back := away(t, a)
				b := a.reloaded(t)
				ticks(b)
				b.graph.savedAtStop()
				back()
				c := a.reloaded(t)
				ticks(c)
				n := c.graph.automation("expects")
				looksBack(n.history())
				worked := 0
				for _, e := range ok(history.List(c.Layout.History(), history.Filter{Hook: "expects"}))(t) {
					if e.Occurrence != missed.Key() {
						t.Errorf("a line of something else: %s %s", e.Occurrence, e.Reason)
					} else if e.Outcome == runstatus.OutcomeSuccess {
						worked++
					}
				}
				want := 1
				if how == "empty" && !ranBefore {
					want = 0
				}
				if gaps := len(n.openGaps(time.Now())); gaps != 0 || worked != want {
					t.Errorf("%d gaps, worked %d times", gaps, worked)
				}
			})
		}
	}
}

func TestWhatWaitsIsTurnedAwayOnlyIfItsAutomationStaysBroken(t *testing.T) {
	for mended, want := range map[bool]runstatus.Outcome{true: runstatus.OutcomeSuccess, false: runstatus.OutcomeStopped} {
		a := testApp(t)
		addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
		addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
		file := Hooks.file(a.Layout, "open-meet")
		p := listen(t, a)
		tick, whole := ticksOn(t, p), mustRead(t, file)
		tick(time.Now())
		writeFile(t, file, "executable: [\n")
		must(t, a.graph.settle(t.Context()))
		n := a.graph.automation("open-meet")
		isHeldUp(t, n, event("1", "meeting.started", time.Now()))
		must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
		if left := n.waits(); n.whileOn() != nil || len(left) != 1 {
			t.Fatalf("as its file breaks: %v waits", left)
		}
		if mended {
			writeFile(t, file, whole)
			must(t, a.graph.settle(t.Context()))
		}
		waitUntil(t, "nothing waiting", func() bool {
			tick(time.Now())
			return n.waitsForNothing()
		})
		waitOutcome(t, a, "open-meet", want)
	}
}

func TestABuiltInStreamHandsAnEventOnOnceAcrossARestart(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "tells", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: app-events, type: status}\n", "cat >> got.jsonl\n")
	for range 2 {
		hear(listen(t, a), appevents.Stream.Name, occurrence.Observed{ID: "n1", Type: "status", At: time.Now()}, occurrence.Observed{ID: "n2", Type: "notification", At: time.Now()})
		if got := gotEvents(a, "tells"); !slices.Equal(got, []string{"n1"}) {
			t.Fatalf("it ran for %v", got)
		}
		restarted(a)
	}
}

func TestAnEventForAnAutomationThatAlreadyActsWaitsBesideItsRunOrNotAtAll(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	listen(t, a)
	defer close(m.gate)
	n := a.graph.automation("triage")
	waits := func(ev occurrence.Observed) { takesIn(a, "triage", ev) }
	waits(event("1", "meeting.started", time.Now()))
	<-m.started
	waits(event("2", "meeting.started", time.Now()))
	if len(n.waits()) != 1 {
		t.Fatalf("an event joined a run already let through: %d waiting", len(n.waits()))
	}
	if waits(event("2", "meeting.started", time.Now())); len(n.waits()) != 1 {
		t.Fatalf("an event waits twice: %+v", n.waits())
	}
}

func onAFullDisk(t *testing.T, front, body string) (p *pipeline, n *automation, history string) {
	t.Helper()
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+front, body)
	addOnEvents(t, a, "greet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	p, n = listen(t, a), a.graph.automation("open-meet")
	return p, n, filepath.Join(a.Layout.History(), "open-meet")
}

func fits(t *testing.T, n *automation, history string) {
	t.Helper()
	must(t, os.Remove(history))
	must(t, decidedNow(n.g.app, n.history(), n.history().looksWhetherItCanBeSaved))
}

func TestWhileItsHistoryCantBeSavedNothingStartsAndWhatCameRunsOnceItCan(t *testing.T) {
	p, n, history := onAFullDisk(t, "each-run: stands-alone\n", "cat >> got.jsonl\n")
	writeFile(t, history, "")
	for i, id := range []string{"1", "2"} {
		p.prints("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
		waitUntil(t, "its history not being saved", func() bool {
			return n.history().cantBeSaved() && len(n.waits()) == i+1 && !n.g.runsOrWillRun("open-meet")
		})
	}
	for what, err := range map[string]error{"by hand": listening{t, p.a}.runs("open-meet"), "a dry run": dryRunOf(t.Context(), n).run(t.Context())} {
		if err == nil || !strings.Contains(err.Error(), "its run history can't be saved") {
			t.Fatalf("%s: %v", what, err)
		}
	}
	if got := gotEvents(p.a, "open-meet"); len(got) > 0 {
		t.Fatalf("it ran for %v", got)
	}
	fits(t, n, history)
	ticksOn(t, p)(time.Now())
	waitUntil(t, "both ran", func() bool { return len(n.waits())+len(n.itsJobs()) == 0 })
	if outcomes, ran := ranFor(t, p.a, "open-meet"); outcomes[runstatus.OutcomeSuccess] != 2 || !slices.Equal(ran, []string{"1", "2"}) {
		t.Fatalf("once it can be saved: %v for %v", outcomes, ran)
	}
}

func TestARunWhoseEndCantBeSavedStaysUntilItIsWithoutHoldingUpTheOthers(t *testing.T) {
	p, n, history := onAFullDisk(t, "", "cat >> got.jsonl\n"+untilExists("go"))
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	waitUntil(t, "it runs", func() bool { return has(n, runstatus.OutcomeRunning) && len(gotEvents(p.a, "open-meet")) == 1 })
	aside := history + ".aside"
	must(t, os.Rename(history, aside))
	writeFile(t, history, "")
	writeFile(t, filepath.Join(p.a.Layout.ProgramData("open-meet"), "go"), "")
	waitUntil(t, "its end can't be saved", func() bool { return has(n, runstatus.OutcomeSuccess) })
	p.prints("cal", []occurrence.Observed{event("2", "meeting.started", time.Now())})
	queued := make(chan error, 1)
	go func() {
		_, err := p.runAsked(t.Context(), RunAsked{Name: "open-meet", Event: new(event("3", "meeting.started", time.Now()))}, io.Discard)
		queued <- err
	}()
	select {
	case err := <-queued:
		if err == nil || !strings.Contains(err.Error(), "its run history can't be saved") {
			t.Fatalf("by hand, while a run of it isn't let go of: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("by hand, it's left queued instead of refused")
	}
	waitUntil(t, "another runs meanwhile", func() bool { return slices.Equal(gotEvents(p.a, "greet"), []string{"1", "2"}) })
	must(t, os.Remove(history))
	must(t, os.Rename(aside, history))
	must(t, decidedNow(p.a, n.history(), n.history().looksWhetherItCanBeSaved))
	waitUntil(t, "both are written down", func() bool { return len(n.waits())+len(n.itsJobs()) == 0 })
	if outcomes, ran := ranFor(t, p.a, "open-meet"); outcomes[runstatus.OutcomeSuccess] != 2 || !slices.Equal(ran, []string{"1", "2"}) {
		t.Fatalf("once it can be saved: %v for %v", outcomes, ran)
	}
}

func TestFiftyWaitBehindARunAndMoreAreMissed(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"rate: 3600\n", "cat >> got.jsonl\n"+untilExists("go"))
	p := listen(t, a)
	burst := make([]occurrence.Observed, dispatch.MaxPending+10)
	for i := range burst {
		burst[i] = event(fmt.Sprint(i), "meeting.started", time.Now())
	}
	p.prints("cal", burst)
	missed := func() int { outcomes, _ := ranFor(t, a, "open-meet"); return outcomes[runstatus.OutcomeMissed] }
	waitUntil(t, "those that are too many missed while the first runs", func() bool { return missed() == 9 })
	writeFile(t, filepath.Join(a.Layout.ProgramData("open-meet"), "go"), "")
	p.sequencer.Going.Wait()
	waitUntil(t, "the rest", func() bool { return len(gotEvents(a, "open-meet")) == dispatch.MaxPending+1 })
	if missed() != 9 {
		t.Fatalf("%d missed", missed())
	}
}

func TestWhatWaitsForItsHistoryToBeSavedCanBeStoppedOnceItIs(t *testing.T) {
	p, n, history := onAFullDisk(t, "", "cat >> got.jsonl\n")
	writeFile(t, history, "")
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	waitUntil(t, "its history not being saved", func() bool {
		return n.history().cantBeSaved() && len(n.waits()) == 1 && !n.g.runsOrWillRun("open-meet")
	})
	if _, err := p.stopAsked(t.Context(), "open-meet"); err == nil {
		t.Fatal("said to be stopped, though that couldn't be written down")
	}
	must(t, os.Remove(history))
	if out, err := p.stopAsked(t.Context(), "open-meet"); err != nil || out.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("stopped: %+v %v", out, err)
	}
	waitUntil(t, "nothing waiting any more", func() bool { return len(n.waits()) == 0 })
	if outcomes, _ := ranFor(t, p.a, "open-meet"); len(outcomes) != 1 || outcomes[runstatus.OutcomeStopped] != 1 {
		t.Fatalf("once it can be saved: %v", outcomes)
	}
}

func TestNothingComesByItselfBeforeItsHistoryIsThere(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	listen(t, a)
	n, exist := a.graph.automation("open-meet"), a.graph.theApp().exists
	all, but := map[string]statustree.Node{}, map[string]statustree.Node{}
	for _, x := range exist.All() {
		all[x.Key()] = x
		if x != statustree.Node(n.history()) {
			but[x.Key()] = x
		}
	}
	a.graph.state.Between(func() { exist.Becomes(but) })
	isHeldUp(t, n, event("1", "meeting.started", time.Now()))
	jobs := n.itsJobs()
	a.graph.state.Between(func() { exist.Becomes(all) })
	if len(jobs) > 0 || len(n.waits()) != 1 {
		t.Fatalf("it ran as %+v, with %d waiting", jobs, len(n.waits()))
	}
}

func TestWhatNeverRanIsAGapWithWhatItsEventHeld(t *testing.T) {
	for what, happens := range map[string]func(t *testing.T, a *App, n *automation){
		"it went stale": func(t *testing.T, a *App, n *automation) {
			must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
		},
		"its stream was deleted": func(t *testing.T, a *App, _ *automation) {
			_, err := asked(a).Delete(Streams, "cal")
			must(t, err)
		},
	} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			ok(asked(a).SetEnabled(Streams, "cal", false))(t)
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\nstaleness: 1h\n", "cat >> got.jsonl\n")
			ev := event("1", "meeting.started", time.Now().Add(-3*time.Hour))
			ev.Heard, ev.Data = ev.At, map[string]any{"link": "it held this"}
			n := a.graph.automation("open-meet")
			isHeldUp(t, n, ev)
			happens(t, a, n)
			ok(asked(a).Gaps("open-meet", time.Now()))(t)
			gaps := n.openGaps(time.Now())
			if len(gaps) != 1 {
				t.Fatalf("its gaps: %+v", gaps)
			}
			if why, _, err := n.recall(gaps[0]); err != nil || why.Observed()[0].Data["link"] != "it held this" {
				t.Fatalf("it would be caught up on for %+v %v", why.Observed(), err)
			}
		})
	}
}

func TestWhatWaitedAsItsStreamWasDeletedIsCaughtUpOnWithWhatItHeldOnceTheStreamIsBack(t *testing.T) {
	a := testApp(t)
	mine := func(a *App) { addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n") }
	mine(a)
	ok(asked(a).SetEnabled(Streams, "cal", false))(t)
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	for _, id := range []string{"1", "2"} {
		ev := event(id, "meeting.started", time.Now())
		ev.Heard, ev.Data = ev.At, map[string]any{"link": "held by " + id}
		isHeldUp(t, a.graph.automation("open-meet"), ev)
	}
	ok(asked(a).Delete(Streams, "cal"))(t)
	if gaps := ok(asked(a).Gaps("open-meet", time.Now()))(t); len(gaps) != 2 {
		t.Fatalf("its gaps once its stream is deleted: %+v", gaps)
	}
	if err := NewClient(a.Layout).StartCatchUp(t.Context(), "open-meet", nil); err == nil {
		t.Fatal("it's caught up on while its stream isn't installed")
	}
	a = a.reloaded(t)
	mine(a)
	caughtUpBy(t, a, "open-meet")
	got := mustRead(t, filepath.Join(a.Layout.ProgramData("open-meet"), "got.jsonl"))
	if ids := gotEvents(a, "open-meet"); !slices.Equal(ids, []string{"1", "2"}) || !strings.Contains(got, "held by 1") || !strings.Contains(got, "held by 2") {
		t.Fatalf("caught up with %q: %s", ids, got)
	}
	if gaps := ok(asked(a).Gaps("open-meet", time.Now()))(t); len(gaps) != 0 {
		t.Fatalf("still gaps: %+v", gaps)
	}
}

func waitsBehind(t *testing.T, a *App, why string) (p *pipeline, n *automation) {
	t.Helper()
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n"+untilExists("go"))
	p, n = listen(t, a), a.graph.automation("open-meet")
	switch why {
	case "its turn":
		p.prints("cal", []occurrence.Observed{event("first", "meeting.started", time.Now())})
		waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
	case "what it needs":
		ok(asked(a).SetEnabled(Streams, "cal", false))(t)
	}
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now())})
	waitUntil(t, "both waiting", func() bool {
		return len(n.waits()) == 2 && (why == "its turn" || !a.graph.runsOrWillRun("open-meet"))
	})
	return p, n
}

func TestWhatWaitsAsTheAppStopsGetsALineAndAtACrashNone(t *testing.T) {
	for _, why := range []string{"its turn", "what it needs"} {
		t.Run(why, func(t *testing.T) {
			a := testApp(t)
			p, _ := waitsBehind(t, a, why)
			crashed := whatACrashLeaves(t, a)
			if why == "its turn" {
				writeFile(t, filepath.Join(crashed.Layout.ProgramData("open-meet"), "go"), "")
			}
			startedAgain(t, crashed, "open-meet")
			if outcomes, _ := ranFor(t, crashed, "open-meet"); outcomes[runstatus.OutcomeStopped] != 0 || len(gotEvents(crashed, "open-meet")) > 1 {
				t.Errorf("after a crash: %v, ran for %v", outcomes, gotEvents(crashed, "open-meet"))
			}
			a.graph.disp.RunsUnder(stopped(t))
			writeFile(t, filepath.Join(a.Layout.ProgramData("open-meet"), "go"), "")
			p.stop()
			a.graph.saysWhatTheStopCut()
			a.graph.savedAtStop()
			b := a.reloaded(t)
			startedAgain(t, b, "open-meet")
			cut := map[string]string{}
			for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: "open-meet"}))(t) {
				if e := ok(b.runEntry(r.ID))(t); r.Outcome == runstatus.OutcomeStopped && r.Reason == cutByTheStop && len(e.Events) == 1 {
					cut[e.Events[0].ID] = fmt.Sprint(e.Events[0].Data["title"])
				}
			}
			if !maps.Equal(cut, map[string]string{"1": "1", "2": "2"}) || slices.ContainsFunc(gotEvents(b, "open-meet"), func(id string) bool { return id != "first" }) {
				t.Errorf("after a stop, cut: %v, ran for %v", cut, gotEvents(b, "open-meet"))
			}
			if gaps := ok(asked(b).Gaps("open-meet", time.Now()))(t); !slices.ContainsFunc(gaps, func(g runstatus.Gap) bool { return g.Occurrence == "cal:1" }) {
				t.Errorf("what was cut can't be caught up on: %+v", gaps)
			}
		})
	}
}

func stopped(t *testing.T) context.Context {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	return ctx
}

func TestABatchStillWaitingAsTheAppStopsIsOneLine(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	for _, id := range []string{"1", "2", "3"} {
		p.prints("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
	}
	waitUntil(t, "all three waiting", func() bool { return len(a.graph.automation("triage").waits()) == 3 })
	a.graph.saysWhatTheStopCut()
	if outcomes, events := ranFor(t, a, "triage"); len(outcomes) != 1 || outcomes[runstatus.OutcomeStopped] != 1 || !slices.Equal(events, []string{"1", "2", "3"}) {
		t.Errorf("cut: %v of %v", outcomes, events)
	}
	close(m.gate)
}

func TestABatchRunsForAllThatCameWhileItWaited(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	var ids []string
	for i := range occurrence.MaxBatch + 4 {
		ids = append(ids, fmt.Sprintf("%03d", i))
		p.prints("cal", []occurrence.Observed{event(ids[i], "meeting.started", time.Now())})
	}
	waitUntil(t, "all of them waiting", func() bool { return len(a.graph.automation("triage").waits()) == len(ids) })
	close(m.gate)
	waitOutcome(t, a, "triage", runstatus.OutcomeSuccess)
	var ran []string
	for _, ev := range ok(a.runEntry(lastRunOf(a, "triage").ID))(t).Events {
		ran = append(ran, ev.ID)
	}
	if outcomes, all := ranFor(t, a, "triage"); outcomes[runstatus.OutcomeSuccess] != 1 || !slices.Equal(ran, ids[4:]) || !slices.Equal(all, ids) {
		t.Errorf("%v for %v, of %v", outcomes, ran, all)
	}
}

func TestAnOutageLosesNoneOfWhatCameAndPausesNothing(t *testing.T) {
	a := testApp(t)
	p, n := waitsBehind(t, a, "what it needs")
	burst := make([]occurrence.Observed, 80)
	for i := range burst {
		burst[i] = event(fmt.Sprint("more ", i), "meeting.started", time.Now())
	}
	p.prints("cal", burst)
	waitUntil(t, "all of them waiting", func() bool { return len(n.waits()) == 82 && !a.graph.runsOrWillRun("open-meet") })
	if outcomes, _ := ranFor(t, a, "open-meet"); len(outcomes) != 0 || n.whileOn() == nil {
		t.Fatalf("recorded %v, on: %t", outcomes, n.whileOn() != nil)
	}
	flood := make([]occurrence.Observed, dispatch.MaxHeldUp)
	for i := range flood {
		flood[i] = event(fmt.Sprint("flood ", i), "meeting.started", time.Now())
	}
	p.prints("cal", flood)
	waitUntil(t, "as many as may waiting", func() bool { return len(n.waits()) == dispatch.MaxHeldUp && !a.graph.runsOrWillRun("open-meet") })
	outcomes, events := ranFor(t, a, "open-meet")
	if outcomes[runstatus.OutcomeMissed] != 82 || len(outcomes) != 1 || !slices.Contains(events, "1") || n.whileOn() == nil || n.history().attempts(time.Now()) != 0 {
		t.Fatalf("recorded %v, for %v, on: %t, counted: %d", outcomes, events, n.whileOn() != nil, n.history().attempts(time.Now()))
	}
}

func TestOnlyWhoListensAsAnEventComesRunsForIt(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	for _, name := range []string{"at-once", "paused"} {
		addOnEvents(t, a, name, "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	}
	p := listen(t, a)
	setEnabled(t, a, "paused", false)
	hear(p, "cal", event("1", "meeting.started", time.Now()), event("old", "meeting.started", hoursAgo(5)))
	setEnabled(t, a, "paused", true)
	hear(p, "cal", event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now()))
	if first, paused := gotEvents(a, "at-once"), gotEvents(a, "paused"); !slices.Equal(first, []string{"1", "2"}) || !slices.Equal(paused, []string{"2"}) {
		t.Fatalf("one ran for %v, the one that was paused for %v", first, paused)
	}
}

func TestAnEventPrintedAgainAfterAWeekDoesntRunAgainAndItsIDMayComeAgain(t *testing.T) {
	for _, each := range []string{"", "each-run: stands-alone\n"} {
		t.Run(each, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 720h\n"+each, "cat >> got.jsonl\n")
			p, long := listen(t, a), time.Now().Add(-streams.SeenFor-time.Minute)
			wasOnSince(t, a, "open-meet", long.Add(-time.Hour))
			again := event("1", "meeting.started", long)
			ok(a.graph.streamLog("cal").New([]occurrence.Observed{again}, "", long))(t)
			recordRun(a, occurrence.Of("open-meet", occurrence.OnEvent, again), runstatus.Run{StartedAt: long, FinishedAt: new(long.Add(time.Second)), Outcome: runstatus.OutcomeSuccess})
			hear(p, "cal", again)
			p.disp.Going.Wait()
			if outcomes, events := ranFor(t, a, "open-meet"); len(events) != 1 || outcomes[runstatus.OutcomeSuccess] != 1 {
				t.Fatalf("printed again: %v for %v", outcomes, events)
			}
			hear(p, "cal", event("2", "meeting.started", time.Now()), event("1", "meeting.started", time.Now().Add(time.Second)))
			waitUntil(t, "its run", func() bool { return slices.Contains(gotEvents(a, "open-meet"), "2") })
		})
	}
}

func TestAnEventPrintedAgainAfterAWeekDoesntWaitTwice(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 720h\n", "cat >> got.jsonl\n")
	p, long := listen(t, a), time.Now().Add(-streams.SeenFor-time.Minute)
	n := a.graph.automation("open-meet")
	wasOnSince(t, a, "open-meet", long.Add(-time.Hour))
	ok(asked(a).SetEnabled(Streams, "cal", false))(t)
	first := event("1", "meeting.started", long)
	first.Heard = long
	ok(a.graph.streamLog("cal").New([]occurrence.Observed{first}, "", long))(t)
	isHeldUp(t, n, first)
	hear(p, "cal", event("1", "meeting.started", time.Now()))
	p.disp.Going.Wait()
	if waits := n.waits(); len(waits) != 1 {
		t.Fatalf("waiting: %+v", waits)
	}
	a.graph.state.Between(func() {
		for _, j := range a.graph.disp.Jobs() {
			if r := j.Work.(*automationRun); j.Standing == dispatch.Held && (r.entry.ID != "" || r.queuedAt != nil) {
				t.Errorf("held up, it still has what it was shown as: %q since %v", r.entry.ID, r.queuedAt)
			}
			if is := jobFacts(j); is.Stands == Held && (!strings.Contains(is.WaitsFor, "the stream cal is paused") || is.SetOffBy != SetOffByAnEvent) {
				t.Errorf("it's said to wait for %q, set off by %q", is.WaitsFor, is.SetOffBy)
			}
		}
	})
	ok(asked(a).SetEnabled(Streams, "cal", true))(t)
	waitUntil(t, "nothing waiting", func() bool { return n.waitsForNothing() && !a.graph.runsOrWillRun("open-meet") })
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("ran for %q", got)
	}
}

func TestAnEventThatMayHaveRunAlreadyIsAGapWhileItsRunsCantBeRead(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 2h\neach-run: stands-alone\n", "cat >> got.jsonl\n")
	p := listen(t, a)
	hear(p, "cal", event("first", "meeting.started", time.Now()))
	writeFile(t, filepath.Join(a.Layout.History(), "open-meet", archive.Stamp(time.Now().Add(-30*time.Minute))+".json"), "{")
	wasOnSince(t, a, "open-meet", time.Now().Add(-2*time.Hour))
	a.graph.savedAtStop()
	b := a.reloaded(t)
	hear(listen(t, b), "cal", event("of an hour ago", "meeting.started", time.Now().Add(-time.Hour)), event("now", "meeting.started", time.Now()))
	gaps := ok(asked(b).Gaps("open-meet", time.Now()))(t)
	if ran := gotEvents(b, "open-meet"); !slices.Equal(ran, []string{"first", "now"}) || len(gaps) != 1 || !strings.Contains(gaps[0].Reason, "may have run already") {
		t.Fatalf("it ran for %v, with the gaps %+v", ran, gaps)
	}
}

func TestWhatComesWhileTheAutomationsCantBeReadRunsOnceTheyCan(t *testing.T) {
	for how, away := range awayFor {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
			wasOnSince(t, a, "open-meet", time.Now().Add(-time.Minute))
			a.graph.savedAtStop()
			writeFile(t, a.Layout.Migrated(), strconv.Itoa(len(migrations)))
			back := away(t, a)
			b := a.reloaded(t)
			p, read := pipelineOf(t, b), make(chan struct{})
			go func() {
				defer close(read)
				p.prints("cal", []occurrence.Observed{event("came", "meeting.started", time.Now())})
			}()
			time.Sleep(50 * time.Millisecond)
			if outcomes, _ := ranFor(t, b, "open-meet"); len(outcomes) != 0 || b.graph.streamLog("cal").LastEventAt() != nil {
				t.Fatalf("while it can't be read: %v, and its log has the event: %t", outcomes, b.graph.streamLog("cal").LastEventAt() != nil)
			}
			back()
			must(t, b.graph.settle(t.Context()))
			<-read
			waitUntil(t, "its run", func() bool { return slices.Equal(gotEvents(b, "open-meet"), []string{"came"}) })
		})
	}
}

func TestWhatComesBeforeTheAppKnowsWhoHearsItIsReadAgainIfItStopsFirst(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	a.graph.savedAtStop()
	writeFile(t, a.Layout.Migrated(), strconv.Itoa(len(migrations)))
	back := awayFor["missing"](t, a)
	b := a.reloaded(t)
	ctx, stop := context.WithCancel(context.Background())
	p, read := begun(t, newPipeline(ctx, b)), make(chan struct{})
	go func() {
		defer close(read)
		p.runner.Change("cal", streams.Read{At: time.Now(), Events: []occurrence.Observed{event("came", "meeting.started", time.Now())}, Cursor: new("after it")})
	}()
	select {
	case <-read:
		t.Error("it was taken while nobody knew who hears it")
	case <-time.After(50 * time.Millisecond):
	}
	stop()
	p.stop()
	<-read
	b.graph.saysWhatTheStopCut()
	b.graph.savedAtStop()
	back()
	c := a.reloaded(t)
	if from, last := c.graph.readsFrom("cal"), c.graph.streamLog("cal").LastEventAt(); from == "after it" || last != nil {
		t.Fatalf("it's read on from %q, and its log has an event of %v", from, last)
	}
}

func TestAStreamThatWasRedIsNotCheckedYetUntilItsReadAfterARestart(t *testing.T) {
	for how, c := range map[string]struct {
		read streams.Read
		told []string
	}{
		"it works":        {streams.Read{Worked: true, Polled: true}, []string{"cal recovered"}},
		"it's up":         {streams.Read{}, []string{"cal recovered"}},
		"it fails":        {streams.Read{Failed: said.T("no network")}, nil},
		"it only started": {streams.Read{Started: true}, nil},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
			tells := func(a *App) (titles []string) {
				for _, notice := range reporters.Told(judgedStatus(t, a, time.Now()), a.graph.notifyTool().told()) {
					titles = append(titles, notice.Title)
					must(t, a.graph.writer.apply(Notification{Notice: notice}))
				}
				return titles
			}
			must(t, fails(a, "cal", "no network"))
			if red := tells(a); len(red) != 1 {
				t.Fatalf("as it fails: %q", red)
			}
			a.graph.savedAtStop()
			a = a.reloaded(t)
			cal := func() runstatus.Node { return published(&judgedStatus(t, a, time.Now()).Status, "stream:cal") }
			if is := cal(); is.Status.Health != runstatus.HealthNone || is.Says.String() != "Not checked yet" || len(tells(a)) != 0 {
				t.Fatalf("not read yet, it's %+v", is)
			}
			c.read.At = time.Now()
			must(t, a.graph.writer.apply(&streamReading{"cal", c.read}))
			if told := tells(a); !slices.Equal(told, c.told) {
				t.Fatalf("told %q, want %q", told, c.told)
			}
			if is := cal().Status.Health; (is == runstatus.HealthError) != (how == "it fails") || (is == runstatus.HealthNone) != (how == "it only started") {
				t.Fatalf("it's %s", is)
			}
		})
	}
}

func TestABurstThatWontRunIsTurnedAwayAFewAtATimeAndNoneIsForgotten(t *testing.T) {
	const burst = 2*turnedAwayAtOnce + 50
	for what, heard := range map[string]time.Time{"it went stale": time.Now().Add(-3 * time.Hour), "it's stopped": time.Now()} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			ok(asked(a).SetEnabled(Streams, "cal", false))(t)
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 1h\n", "true\n")
			n := a.graph.automation("open-meet")
			lines := func() int { return len(ok(n.history().runs.Listed())(t)) }
			waits := make([]occurrence.Observed, burst)
			for i := range waits {
				waits[i] = event(fmt.Sprint(i), "meeting.started", heard)
				waits[i].Heard = heard
			}
			isHeldUp(t, n, waits...)
			if what == "it's stopped" {
				ok(n.turnsAwayWhatWaits(stoppedWhileWaiting))(t)
			} else {
				before := lines()
				must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
				if at := lines() - before; at != turnedAwayAtOnce {
					t.Errorf("%d lines in one write", at)
				}
				listen(t, a)
				waitUntil(t, "nothing waiting", func() bool { return n.waitsForNothing() })
			}
			if got := lines(); got != burst {
				t.Errorf("%d lines for %d events", got, burst)
			}
		})
	}
}

func TestAPollIsOverThoughWhatHearsItsEventsIsHeldUp(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	p := listen(t, a)
	held, heard := make(chan struct{}), make(chan struct{})
	needed(a, &slow{hooks: func(g *graph, n *slow) {
		own(g, n, sequencer.Automator, does("be held up"), []fromOutside{onStream("cal")}, func(context.Context, *App, sequencer.Fired) (toOutside, error) {
			close(heard)
			<-held
			return toOutside{}, nil
		})
	}})
	over := make(chan struct{})
	go func() {
		p.runner.Change("cal", streams.Read{At: time.Now(), Events: []occurrence.Observed{event("1", "meeting.started", time.Now())}})
		close(over)
	}()
	<-heard
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Error("it waits for what hears its events")
	}
	close(held)
}
