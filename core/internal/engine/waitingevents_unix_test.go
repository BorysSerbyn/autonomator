//go:build unix

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
		a.graph.writer.betweenChanges(func() { copied = os.CopyFS(left, os.DirFS(a.Layout.Data())) == nil })
		return copied
	})
	return NewApp(LayoutOf(filepath.Join(left, filepath.Base(a.Layout.Config()))), a.Plugins.Secrets)
}

func startedAgain(t *testing.T, b *App, hook string) {
	t.Helper()
	startDaemon(t, b, hook)
	waitUntil(t, "nothing waiting for its turn", func() bool {
		return len(b.graph.automation(hook).waits.Runs()) == 0 && !b.graph.disp.Busy(hook)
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
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 2s\n", "cat >> got.jsonl\n"+untilExists("go"))
			p := listen(t, a)
			p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())})
			waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
			if missed > 0 {
				time.Sleep(2 * time.Second)
			} else {
				setEnabled(t, a, "open-meet", false)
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
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	addOnEvents(t, a, "greet", "greet.prompt", "---\nautonomator.on: {stream: cal, type: guest.came}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	var held []string
	for i := range occurrence.MaxBatch + 4 {
		id := fmt.Sprintf("%03d", i)
		p.prints("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
		if i >= 5 {
			held = append(held, id)
		}
	}
	p.prints("cal", []occurrence.Observed{event("guest", "guest.came", time.Now())})
	held = append(held, "guest")
	waitOutcome(t, a, "triage", runstatus.OutcomeQueued)
	waitOutcome(t, a, "greet", runstatus.OutcomeQueued)
	b := whatACrashLeaves(t, a)
	must(t, os.RemoveAll(filepath.Join(b.Layout.Streams(), "cal")))
	startedAgain(t, b, "triage")
	close(m.gate)
	for hook, want := range map[string][]string{"triage": held, "greet": {"guest"}} {
		waitOutcome(t, b, hook, runstatus.OutcomeSuccess)
		if outcomes, ran := ranFor(t, b, hook); len(outcomes) != 1 || outcomes[runstatus.OutcomeSuccess] != 1 || !slices.Equal(ran, want) {
			t.Errorf("%s: %v for %v", hook, outcomes, ran)
		}
	}
}

func TestABatchThatBeganBeforeACrashIsntRunAgainHoweverBig(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: cal}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	for i := range 5 {
		ev := event(fmt.Sprint(i), "meeting.started", time.Now())
		ev.Data = map[string]any{"notes": strings.Repeat("x", history.EventsCap/2)}
		p.prints("cal", []occurrence.Observed{ev})
	}
	stillWaiting := t.TempDir()
	must(t, os.CopyFS(stillWaiting, os.DirFS(a.Layout.Waiting("triage"))))
	close(m.gate)
	waitOutcome(t, a, "triage", runstatus.OutcomeSuccess)
	b := whatACrashLeaves(t, a)
	must(t, os.CopyFS(b.Layout.Waiting("triage"), os.DirFS(stillWaiting)))
	startedAgain(t, b, "triage")
	if outcomes, _ := ranFor(t, b, "triage"); outcomes[runstatus.OutcomeSuccess] != 1 || len(outcomes) != 1 {
		t.Fatalf("the batch: %v", outcomes)
	}
}

func TestAnEventLoggedBeforeACrashIsHandedOnAfterIt(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	listen(t, a)
	must(t, a.graph.writer.apply(&streamReading{Name: "cal", Read: streams.Read{At: time.Now(), Events: []occurrence.Observed{event("1", "meeting.started", time.Now())}}}))
	b := whatACrashLeaves(t, a)
	startDaemon(t, b, "open-meet")
	waitOutcome(t, b, "open-meet", runstatus.OutcomeSuccess)
	if _, ran := ranFor(t, b, "open-meet"); !slices.Equal(ran, []string{"1"}) {
		t.Fatalf("ran for %v", ran)
	}
}

func TestARunThatCantBePutOnRecordDoesntBegin(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	p := listen(t, a)
	writeFile(t, filepath.Join(a.Layout.History(), "open-meet"), "")
	p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
	p.disp.Wait()
	if got := gotEvents(a, "open-meet"); len(got) != 0 {
		t.Fatalf("it ran for %v", got)
	}
}
