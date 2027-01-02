//go:build unix

package engine

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAnEarlierVersionsStreamLogSaysOnlyWhatCameAndWhatWaitedGetsALineOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	for _, name := range []string{"waits", "has-its-line"} {
		addOnEvents(t, a, name, "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	}
	now := time.Now().Truncate(time.Second)
	held := event("held", "meeting.started", now.Add(-time.Minute))
	held.Data = map[string]any{"link": "it held this"}
	recordRun(a, occurrence.Of("has-its-line", occurrence.OnEvent, held), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess})
	log := a.Layout.StreamLog("cal")
	formerly(t, log, now.Add(-time.Hour), map[string]any{"event": "over", "at": now.Add(-time.Hour), "cursor": "c1"})
	formerly(t, log, now.Add(-time.Minute), map[string]any{"event": "held", "at": now.Add(-time.Minute), "cursor": "c2", "handsOn": map[string]any{
		"id": "held", "type": held.Type, "at": held.At, "stream": "cal", "data": held.Data, "heardBy": []string{"waits", "has-its-line", "deleted-since"}}})
	formerly(t, log, now, map[string]any{"at": now, "cursor": "c3", "failing": map[string]any{"error": "no network", "since": now}})
	a.graph.savedAtStop()
	for range 2 {
		must(t, streamLogsSayWhatCame(&App{Layout: a.Layout}, nil))
	}
	for _, path := range ok(filepath.Glob(filepath.Join(log, "*.json")))(t) {
		if is := mustRead(t, path); strings.Contains(is, "handsOn") || strings.Contains(is, "it held this") {
			t.Errorf("still in its log: %s", is)
		}
	}
	b := a.reloaded(t)
	is := b.graph.streamLog("cal")
	if at := is.LastEventAt(); is.Cursor() != "c3" || at == nil || !at.Equal(now.Add(-time.Minute)) {
		t.Errorf("it's read from %q, its last event at %v", is.Cursor(), at)
	}
	if fresh, _ := is.New([]occurrence.Observed{{ID: "over"}, held, {ID: "new"}}, "c4", time.Now()); len(fresh) != 1 || fresh[0].ID != "new" {
		t.Errorf("new to it: %+v", fresh)
	}
	outcomes, events := ranFor(t, b, "waits")
	if outcomes[runstatus.OutcomeStopped] != 1 || len(outcomes) != 1 || !slices.Equal(events, []string{"held"}) {
		t.Errorf("what waited: %v for %v", outcomes, events)
	}
	if last := ok(b.runEntry(lastRunOf(b, "waits").ID))(t); last.Events[0].Data["link"] != "it held this" || !last.StandsAlone {
		t.Errorf("it can't be caught up on: %+v", last)
	}
	if outcomes, _ := ranFor(t, b, "has-its-line"); outcomes[runstatus.OutcomeSuccess] != 1 || len(outcomes) != 1 {
		t.Errorf("what had its line: %v", outcomes)
	}
}
