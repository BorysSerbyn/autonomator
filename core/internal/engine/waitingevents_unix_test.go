//go:build unix

package engine

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/state"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

func stillWaiting(t *testing.T, a *App, stream string) (events []string) {
	t.Helper()
	for _, ev := range ok(a.graph.streamLog(stream).Waiting())(t) {
		events = append(events, ev.ID)
	}
	return events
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

func TestWhatWaitedAtACrashAndCantRunAfterItIsLetGoOf(t *testing.T) {
	for how, missed := range map[string]int{"it was paused": 0, "it went stale": 2} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 2s\n", "cat >> got.jsonl\n"+untilExists("go"))
			p := listen(t, a)
			p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())})
			waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
			if missed > 0 {
				time.Sleep(2 * time.Second)
			} else {
				setEnabled(t, a, "open-meet", false)
				p.prints("cal", []occurrence.Observed{event("4", "meeting.started", time.Now())})
				if left := len(a.graph.automation("open-meet").waits()); left != 0 {
					t.Fatalf("%d wait, once one came while it's paused", left)
				}
				waitUntil(t, "its pause saved", func() bool {
					return strings.Contains(mustRead(t, a.Layout.StateOf("automation:open-meet")), `"paused"`)
				})
			}
			b := whatACrashLeaves(t, a)
			startedAgain(t, b, "open-meet")
			writeFile(t, filepath.Join(a.Layout.ProgramData("open-meet"), "go"), "")
			outcomes := map[runstatus.Outcome]int{}
			for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: "open-meet"}))(t) {
				outcomes[r.Outcome]++
			}
			if got := gotEvents(b, "open-meet"); len(got) != 1 || outcomes[runstatus.OutcomeFailed] != 1 || outcomes[runstatus.OutcomeMissed] != missed || len(outcomes) > 2 {
				t.Fatalf("ran for %v, recorded %v", got, outcomes)
			}
		})
	}
}

func TestWhatIsInLineAtACrashRunsAfterItForWhatItHeld(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	addOnEvents(t, a, "greet", "greet.prompt", "---\nautonomator.on: {stream: cal, type: guest.came}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	var held []string
	tooMany := map[string][]string{"triage": {"000", "001", "002", "003", "004"}}
	for i := range occurrence.MaxBatch + 4 {
		id := fmt.Sprintf("%03d", i)
		p.prints("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
		if i >= 5 {
			held = append(held, id)
		}
	}
	p.prints("cal", []occurrence.Observed{event("guest", "guest.came", time.Now())})
	held = append(held, "guest")
	for _, name := range []string{"triage", "greet"} {
		waitUntil(t, name+" being in line", func() bool { return has(a.graph.automation(name), runstatus.OutcomeQueued) })
	}
	b := whatACrashLeaves(t, a)
	startedAgain(t, b, "triage")
	close(m.gate)
	for hook, want := range map[string][]string{"triage": held, "greet": {"guest"}} {
		waitOutcome(t, b, hook, runstatus.OutcomeSuccess)
		last := ok(b.runEntry(lastRunOf(b, hook).ID))(t)
		var ran []string
		for _, ev := range last.Events {
			ran = append(ran, ev.ID)
		}
		if outcomes, all := ranFor(t, b, hook); outcomes[runstatus.OutcomeSuccess] != 1 || !slices.Equal(ran, want) || !slices.Equal(all, slices.Concat(tooMany[hook], want)) {
			t.Errorf("%s: %v for %v, of %v", hook, outcomes, ran, all)
		}
	}
}

func TestABatchThatBeganBeforeACrashIsntRunAgainHoweverBig(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	var batch []occurrence.Observed
	for i := range 5 {
		ev := event(fmt.Sprint(i), "meeting.started", time.Now())
		ev.Data = map[string]any{"notes": strings.Repeat("x", history.EventsCap/2)}
		batch = append(batch, ev)
		p.prints("cal", []occurrence.Observed{ev})
	}
	stillWaiting := t.TempDir()
	must(t, os.CopyFS(stillWaiting, os.DirFS(a.Layout.StreamLog("cal"))))
	close(m.gate)
	waitOutcome(t, a, "triage", runstatus.OutcomeSuccess)
	waitUntil(t, "what waited let go of", func() bool { return len(a.graph.automation("triage").waits()) == 0 })
	b := whatACrashLeaves(t, a)
	must(t, os.RemoveAll(b.Layout.StreamLog("cal")))
	must(t, os.CopyFS(b.Layout.StreamLog("cal"), os.DirFS(stillWaiting)))
	startedAgain(t, b, "triage")
	if outcomes, _ := ranFor(t, b, "triage"); outcomes[runstatus.OutcomeSuccess] != 1 || len(outcomes) != 1 {
		t.Fatalf("the batch: %v", outcomes)
	}
	if takesIn(b, "triage", batch...); len(b.graph.automation("triage").waits()) != 0 {
		t.Fatalf("handed on again, %d of it wait", len(b.graph.automation("triage").waits()))
	}
}

func TestWhatWaitedAtACrashRunsThoughTheCatchUpHasNothingLeft(t *testing.T) {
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
	waitsInLine(a, occurrence.Of("open-meet", occurrence.OnEvent, event("1", "meeting.started", now)))
	b := whatACrashLeaves(t, a)
	startedAgain(t, b, "open-meet")
	waitUntil(t, "its catch-up over", func() bool { return !b.graph.automation("open-meet").catchesUp() })
	if got := gotEvents(b, "open-meet"); !slices.Equal(got, []string{"1"}) {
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

func TestAnEventLoggedBeforeACrashIsHandedOnAfterIt(t *testing.T) {
	for how, c := range map[string]struct {
		stream, staleness string
		handedOn          bool
		want              runstatus.Outcome
		older             bool
	}{
		"to no one yet":                {"cal", "1h", false, runstatus.OutcomeSuccess, false},
		"by an older version":          {"cal", "1h", false, runstatus.OutcomeSuccess, true},
		"by a stream of the app's own": {"app-events", "1h", false, runstatus.OutcomeSuccess, false},
		"once it went stale":           {"cal", "1s", false, runstatus.OutcomeMissed, false},
		"to one who has it already":    {"cal", "1h", true, runstatus.OutcomeSuccess, false},
	} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "acts", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: "+c.stream+", type: status}\nstaleness: "+c.staleness+"\n", "cat >> got.jsonl\n")
			p := listen(t, a)
			evs := []occurrence.Observed{{ID: "1", Type: "status", At: time.Now(), Stream: c.stream}}
			var b *App
			a.graph.state.HandsOn = func(state.News) { b = whatACrashLeaves(t, a) }
			must(t, a.graph.writer.apply(&streamReading{Name: c.stream, Read: streams.Read{At: time.Now(), Events: evs}}))
			for _, file := range ok(filepath.Glob(filepath.Join(b.Layout.StreamLog(c.stream), "*.json")))(t) {
				if logged := mustRead(t, file); c.older {
					writeFile(t, file, regexp.MustCompile(`,\s*"heardBy":\s*\[[^]]*\]`).ReplaceAllString(logged, ""))
				} else if !strings.Contains(logged, `"heardBy"`) {
					t.Fatalf("who heard it isn't logged: %s", logged)
				}
			}
			if c.handedOn {
				takesIn(a, "acts", evs...)
				waitOutcome(t, a, "acts", runstatus.OutcomeSuccess)
				must(t, os.CopyFS(filepath.Join(b.Layout.History(), "acts"), os.DirFS(filepath.Join(a.Layout.History(), "acts"))))
			}
			p.sequencer.Going.Wait()
			if c.want == runstatus.OutcomeMissed {
				time.Sleep(time.Second)
			}
			startDaemon(t, b, "acts")
			waitOutcome(t, b, "acts", c.want)
			waitUntil(t, "nothing waiting", func() bool { return len(b.graph.automation("acts").waits()) == 0 && !b.graph.runsOrWillRun("acts") })
			if outcomes, ran := ranFor(t, b, "acts"); outcomes[c.want] != 1 || !slices.Equal(ran, []string{"1"}) {
				t.Fatalf("%v for %v", outcomes, ran)
			}
		})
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

func TestWhatWaitsOrComesWhileTheAutomationsCantBeReadRunsOnceTheyCan(t *testing.T) {
	for how, away := range awayFor {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
			must(t, a.graph.streamLog("cal").WaitsAlsoFor(event("waited", "meeting.started", time.Now()), "open-meet"))
			a.graph.savedAtStop()
			writeFile(t, a.Layout.Migrated(), strconv.Itoa(len(migrations)))
			back := away(t, a)
			b := a.reloaded(t)
			p := pipelineOf(t, b)
			came := []occurrence.Observed{event("came", "meeting.started", time.Now())}
			p.prints("cal", came)
			tick := ticksOn(t, p)
			for i := range 3 {
				tick(time.Now().Add(time.Duration(i-3) * time.Second))
			}
			if outcomes, _ := ranFor(t, b, "open-meet"); len(outcomes) != 0 || len(stillWaiting(t, b, "cal")) != 2 {
				t.Fatalf("while it can't be read: lines %v, waiting %v", outcomes, stillWaiting(t, b, "cal"))
			}
			back()
			must(t, b.graph.settle(t.Context()))
			b.graph.saysWhoTheyWaitFor(t.Context(), "cal", came)
			waitUntil(t, "nothing waiting", func() bool {
				tick(time.Now())
				return len(stillWaiting(t, b, "cal")) == 0 && !b.graph.runsOrWillRun("open-meet")
			})
			if outcomes, ran := ranFor(t, b, "open-meet"); outcomes[runstatus.OutcomeSuccess] != 2 || !slices.Equal(ran, []string{"came", "waited"}) {
				t.Fatalf("once it can: %v for %v", outcomes, ran)
			}
		})
	}
}

func TestThatNothingCameRunsOnceThoughTheAutomationsWereAwayAtALaterStart(t *testing.T) {
	opened := time.Now().Truncate(time.Minute).Add(-13 * time.Minute)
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
				addOnEvents(t, a, "expects", "program.yaml", recordingHook+"expect: {schedule: \""+hourly+"\", grace: 10m}\neach-run: stands-alone\n", "cat >> got.jsonl\n")
				must(t, a.change(&changeOf[*automation]{a.graph.automation("expects"), func(n *automation) error {
					n.isNowAt(&occurrence.Place{Missed: []time.Time{opened}})
					return nil
				}}))
				if ranBefore {
					recordRun(a, occurrence.Of("expects", occurrence.OnEvent, missed), runstatus.Run{StartedAt: time.Now(), FinishedAt: new(time.Now()), Outcome: runstatus.OutcomeSuccess})
				}
				a.graph.savedAtStop()
				writeFile(t, a.Layout.Migrated(), strconv.Itoa(len(migrations)))
				ticks := func(b *App) {
					tick := ticksOn(t, pipelineOf(t, b))
					for i := range 4 {
						tick(time.Now().Add(time.Duration(i-4) * time.Second))
						time.Sleep(100 * time.Millisecond)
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
				if gaps, turnedAway := len(n.openGaps(time.Now())), how == "empty" && !ranBefore; turnedAway && (gaps != 1 || worked != 0) || !turnedAway && (gaps != 0 || worked != 1) {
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
		must(t, a.graph.streamLog("cal").WaitsAlsoFor(event("1", "meeting.started", time.Now()), "open-meet"))
		n := a.graph.automation("open-meet")
		must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
		if left := stillWaiting(t, a, "cal"); n.whileOn() != nil || len(left) != 1 {
			t.Fatalf("as its file breaks: %v waits", left)
		}
		if mended {
			writeFile(t, file, whole)
			must(t, a.graph.settle(t.Context()))
		}
		waitUntil(t, "nothing waiting", func() bool {
			tick(time.Now())
			return len(stillWaiting(t, a, "cal")) == 0
		})
		waitOutcome(t, a, "open-meet", want)
	}
}

func TestAnEventThatEndedInALineWhileItsStreamWasAwayDoesntRunOnceItsBack(t *testing.T) {
	a := testApp(t)
	cal := filepath.Dir(addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n").Path())
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n"+untilExists("go")+"exit 1\n")
	p := listen(t, a)
	n, tick := a.graph.automation("open-meet"), ticksOn(t, p)
	began := time.Now()
	evs := []occurrence.Observed{event("1", "meeting.started", began), event("2", "meeting.started", began)}
	p.prints("cal", evs)
	waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
	must(t, os.Rename(cal, cal+".aside"))
	waitUntil(t, "its stream is gone", func() bool { return loaded(a).at(Streams, "cal") == nil })
	must(t, a.graph.writer.apply(&changeOf[*runHistory]{n.history(), func(its *runHistory) error {
		return its.turnsAway(notRun(occurrence.Of("open-meet", occurrence.OnEvent, evs[1]), droppedRun(nil, "not run")))
	}}))
	writeFile(t, filepath.Join(a.Layout.ProgramData("open-meet"), "go"), "")
	waitUntil(t, "the first run over", func() bool { return !a.graph.runsOrWillRun("open-meet") })
	must(t, os.Rename(cal+".aside", cal))
	waitUntil(t, "its stream is back", func() bool { return loaded(a).at(Streams, "cal") != nil })
	waitUntil(t, "nothing of it waits", func() bool { return !a.graph.streamLog("cal").WaitsFor("open-meet") })
	for range 2 {
		tick(time.Now())
		p.sequencer.Going.Wait()
	}
	b := whatACrashLeaves(t, a)
	startedAgain(t, b, "open-meet")
	if got := gotEvents(b, "open-meet"); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("it ran for %v", got)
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

func TestAnEventThatCouldntRunYetRunsAfterACrashOnlyForWhoTookIt(t *testing.T) {
	p, n, history := onAFullDisk(t, "", "cat >> got.jsonl\n")
	a := p.a
	setEnabled(t, a, "greet", false)
	writeFile(t, history, "")
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	waitUntil(t, "its history not being saved", func() bool {
		return n.history().cantBeSaved() && len(n.waits()) == 1 && !n.g.runsOrWillRun("open-meet")
	})
	must(t, os.Remove(history))
	setEnabled(t, a, "greet", true)
	waitUntil(t, "its resuming saved", func() bool {
		raw, _ := os.ReadFile(a.Layout.StateOf("automation:greet"))
		return !strings.Contains(string(raw), `"paused"`)
	})
	b := whatACrashLeaves(t, a)
	startedAgain(t, b, "open-meet")
	waitUntil(t, "its run", func() bool { return slices.Equal(gotEvents(b, "open-meet"), []string{"1"}) })
	waitUntil(t, "nothing waiting on its stream", func() bool { return len(stillWaiting(t, b, "cal")) == 0 })
	waitUntil(t, "nothing running", func() bool {
		return b.graph.automation("greet").waitsForNothing() && !b.graph.runsOrWillRun("greet")
	})
	if got := gotEvents(b, "greet"); len(got) != 0 {
		t.Fatalf("one that was paused as it came ran for %v", got)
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
	first := waitsInLine(a, occurrence.Of("open-meet", occurrence.OnEvent, event("1", "meeting.started", time.Now())))
	but := map[string]statustree.Node{}
	for _, x := range exist.All() {
		if x != statustree.Node(n.history()) {
			but[x.Key()] = x
		}
	}
	a.graph.state.Between(func() { exist.Becomes(but) })
	first.Work.Does(t.Context())
	if len(n.itsJobs()) > 0 || len(n.waits()) != 1 {
		t.Fatalf("it ran as %+v, with %d waiting", n.itsJobs(), len(n.waits()))
	}
}

func TestAnEventStaysOnItsStreamUntilEachThatTookItHasALine(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	addOnEvents(t, a, "at-once", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	addOnEvents(t, a, "slow", "routine.yaml", recordingHook, "cat >> got.jsonl\n"+untilExists("go"))
	addOnEvents(t, a, "paused", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	addOnEvents(t, a, "deleted", "routine.yaml", recordingHook, "cat >> got.jsonl\n"+untilExists("go"))
	addOnEvents(t, a, "other", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal, type: meeting.ended}\n", "true\n")
	p := listen(t, a)
	setEnabled(t, a, "paused", false)
	isFor := func(a *App, event string) (names []string) {
		for _, name := range []string{"at-once", "slow", "paused", "deleted", "other"} {
			if is, _ := a.graph.streamLog("cal").IsFor(event, name); is {
				names = append(names, name)
			}
		}
		return names
	}
	first, second, old := event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now()), event("old", "meeting.started", hoursAgo(5))
	look := &changeOf[*appNode]{a.graph.theApp(), func(*appNode) error {
		if got := isFor(a, "1"); !slices.Equal(got, []string{"at-once", "slow", "deleted"}) || len(isFor(a, "old")) != 0 {
			t.Errorf("taken by %v, and one too old by %v", got, isFor(a, "old"))
		}
		return nil
	}}
	must(t, a.graph.writer.apply(&streamReading{Name: "cal", Read: streams.Read{At: time.Now(), Events: []occurrence.Observed{first, second, old}}}, look))
	waitUntil(t, "only what still waits is left", func() bool {
		return slices.Equal(isFor(a, "1"), []string(nil)) && slices.Equal(isFor(a, "2"), []string{"slow", "deleted"})
	})
	if left := ok(a.graph.streamLog("cal").Waiting())(t); len(left) != 1 || left[0].Data["title"] != "2" {
		t.Fatalf("the content it still needs: %+v", left)
	}
	must(t, os.RemoveAll(filepath.Dir(Hooks.file(a.Layout, "deleted"))))
	p.a.graph.asksFor(t.Context(), a.graph.dataFolder().looker)
	writeFile(t, filepath.Join(a.Layout.ProgramData("slow"), "go"), "")
	writeFile(t, filepath.Join(a.Layout.ProgramData("deleted"), "go"), "")
	waitUntil(t, "nothing waiting", func() bool { return len(stillWaiting(t, a, "cal")) == 0 })
	waitUntil(t, "the slow one having run for both", func() bool { return slices.Equal(gotEvents(a, "slow"), []string{"1", "2"}) })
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
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\nstaleness: 1h\n", "cat >> got.jsonl\n")
			ev := event("1", "meeting.started", time.Now().Add(-3*time.Hour))
			ev.Heard, ev.Data = ev.At, map[string]any{"link": "it held this"}
			must(t, a.graph.streamLog("cal").WaitsAlsoFor(ev, "open-meet"))
			n := a.graph.automation("open-meet")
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
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	for _, id := range []string{"1", "2"} {
		ev := event(id, "meeting.started", time.Now())
		ev.Heard, ev.Data = ev.At, map[string]any{"link": "held by " + id}
		must(t, a.graph.streamLog("cal").WaitsAlsoFor(ev, "open-meet"))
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

func TestABurstThatWontRunIsTurnedAwayAFewAtATimeAndNoneIsForgotten(t *testing.T) {
	const burst = 2*turnedAwayAtOnce + 50
	for what, heard := range map[string]time.Time{"it went stale": time.Now().Add(-3 * time.Hour), "it's stopped": time.Now()} {
		t.Run(what, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 1h\n", "true\n")
			n := a.graph.automation("open-meet")
			lines := func() int { return len(ok(n.history().runs.Listed())(t)) }
			for i := range burst {
				ev := event(fmt.Sprint(i), "meeting.started", heard)
				ev.Heard = ev.At
				must(t, a.graph.streamLog("cal").WaitsAlsoFor(ev, n.name))
			}
			if what == "it's stopped" {
				ok(n.turnsAwayWhatWaits(stoppedWhileWaiting))(t)
			} else {
				must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
				if at := lines(); at != turnedAwayAtOnce {
					t.Errorf("%d lines in one write", at)
				}
				listen(t, a)
				waitUntil(t, "nothing waiting", func() bool { return len(stillWaiting(t, a, "cal")) == 0 })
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
