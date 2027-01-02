//go:build unix

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestAnEarlierVersionsStreamLogSaysWhatCameAlsoBeforeItsConvertedAndWhatWaitedGetsALineOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "exec sleep 100\n")
	for _, name := range []string{"waits", "has-its-line", "listened", "was-paused"} {
		addOnEvents(t, a, name, "routine.yaml", recordingHook+"each-run: stands-alone\n", "cat >> got.jsonl\n")
	}
	setEnabled(t, a, "was-paused", false)
	now := time.Now().Truncate(time.Second)
	held := event("held", "meeting.started", now.Add(-time.Minute))
	held.Data = map[string]any{"link": "it held this"}
	recordRun(a, occurrence.Of("has-its-line", occurrence.OnEvent, held), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess})
	log := a.Layout.StreamLog("cal")
	formerly(t, log, now.Add(-time.Hour), map[string]any{"event": "over", "at": now.Add(-time.Hour), "cursor": "c1"})
	formerly(t, log, now.Add(-time.Minute), map[string]any{"event": "held", "at": now.Add(-time.Minute), "cursor": "c2", "handsOn": map[string]any{
		"id": "held", "type": held.Type, "at": held.At, "stream": "cal", "data": held.Data, "heardBy": []string{"waits", "has-its-line", "deleted-since", "listened"}}})
	formerly(t, log, now.Add(-30*time.Second), map[string]any{"event": "as it started", "at": now.Add(-30 * time.Second), "cursor": "c2", "handsOn": map[string]any{
		"id": "as it started", "type": held.Type, "at": held.At, "stream": "cal", "data": held.Data, "moreMayHear": true}})
	formerly(t, log, now, map[string]any{"at": now, "cursor": "c3", "failing": map[string]any{"error": "no network", "since": now}})
	a.graph.savedAtStop()
	b := a.reloaded(t)
	if came := b.graph.streamLog("cal").Came(now.Add(-2*time.Hour), func(ev occurrence.Observed) bool {
		return ev.ID == "held" && ev.Type == held.Type && ev.At.Equal(held.At)
	}); !came {
		t.Error("what it says came isn't known before the conversion")
	}
	for range 2 {
		must(t, whatWaitedOnStreamsIsNotRun(&App{Layout: a.Layout}, nil))
	}
	b = a.reloaded(t)
	is := ok(streams.OpenLog(b.Layout.StreamLog("cal")))(t)
	if at := is.LastEventAt(); is.Cursor() != "c3" || at == nil || !at.Equal(now.Add(-30*time.Second)) {
		t.Errorf("it's read from %q, its last event at %v", is.Cursor(), at)
	}
	if fresh, _ := is.New([]occurrence.Observed{{ID: "over"}, held, {ID: "new"}}, "c4", time.Now()); len(fresh) != 1 || fresh[0].ID != "new" {
		t.Errorf("new to it: %+v", fresh)
	}
	outcomes, events := ranFor(t, b, "waits")
	if outcomes[runstatus.OutcomeStopped] != 2 || len(outcomes) != 1 || !slices.Equal(events, []string{"as it started", "held"}) {
		t.Errorf("what waited: %v for %v", outcomes, events)
	}
	if outcomes, _ := ranFor(t, b, "was-paused"); len(outcomes) != 0 {
		t.Errorf("what was paused: %v", outcomes)
	}
	if last := ok(b.runEntry(lastRunOf(b, "waits").ID))(t); last.Events[0].Data["link"] != "it held this" || !last.StandsAlone {
		t.Errorf("it can't be caught up on: %+v", last)
	}
	if outcomes, _ := ranFor(t, b, "has-its-line"); outcomes[runstatus.OutcomeSuccess] != 1 || outcomes[runstatus.OutcomeStopped] != 1 || len(outcomes) != 2 {
		t.Errorf("what had its line: %v", outcomes)
	}
}
