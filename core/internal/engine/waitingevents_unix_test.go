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
)

func startedOnWhatACrashLeaves(t *testing.T, a *App, hook string) *App {
	t.Helper()
	var left string
	waitUntil(t, "a copy of the data folder", func() (copied bool) {
		left = t.TempDir()
		a.graph.writer.betweenChanges(func() { copied = os.CopyFS(left, os.DirFS(a.Layout.Data())) == nil })
		return copied
	})
	b := NewApp(LayoutOf(filepath.Join(left, filepath.Base(a.Layout.Config()))), a.Plugins.Secrets)
	startDaemon(t, b, hook)
	waitUntil(t, "nothing waiting for its turn", func() bool {
		return !strings.Contains(stateOnDisk(t, b.Layout.StreamLog("cal")), `"waits"`) && !b.graph.disp.Busy(hook)
	})
	return b
}

func stateOnDisk(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	for _, path := range ok(filepath.Glob(filepath.Join(dir, "*.json")))(t) {
		b, _ := os.ReadFile(path)
		all.Write(b)
	}
	return all.String()
}

func TestWhatWaitedAtACrashAndCantRunAfterItIsLetGoOf(t *testing.T) {
	for how, missed := range map[string]int{"it was paused": 0, "it went stale": 2} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 2s\n", "cat >> got.jsonl\n"+untilExists("go"))
			p := listen(t, a)
			p.heard("cal", []occurrence.Observed{event("1", "meeting.started", time.Now()), event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())})
			waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
			if missed > 0 {
				time.Sleep(2 * time.Second)
			} else {
				setEnabled(t, a, "open-meet", false)
				waitUntil(t, "its pause saved", func() bool {
					return strings.Contains(mustRead(t, a.Layout.StateOf("automation:open-meet")), `"paused"`)
				})
			}
			b := startedOnWhatACrashLeaves(t, a, "open-meet")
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
	for i := range occurrence.MaxBatch + 5 {
		id := fmt.Sprintf("%03d", i)
		p.heard("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
		if i >= 5 {
			held = append(held, id)
		}
	}
	p.heard("cal", []occurrence.Observed{event("guest", "guest.came", time.Now())})
	held = append(held[1:], "guest")
	waitOutcome(t, a, "triage", runstatus.OutcomeQueued)
	waitOutcome(t, a, "greet", runstatus.OutcomeQueued)
	b := startedOnWhatACrashLeaves(t, a, "triage")
	close(m.gate)
	waitOutcome(t, b, "greet", runstatus.OutcomeSuccess)
	if greeted := ok(history.List(b.Layout.History(), history.Filter{Hook: "greet"}))(t); len(greeted) != 1 {
		t.Errorf("one guest was greeted in %d runs: %+v", len(greeted), greeted)
	}
	var ran []string
	for _, r := range ok(history.List(b.Layout.History(), history.Filter{Hook: "triage"}))(t) {
		if r.Outcome != runstatus.OutcomeSuccess {
			continue
		}
		for _, ev := range ok(b.runEntry(r.ID))(t).Events {
			ran = append(ran, ev.ID)
		}
	}
	if slices.Sort(ran); !slices.Equal(ran, held) {
		t.Fatalf("ran for %v", ran)
	}
}
