package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestWhatIsPastItsKeepingGoesWhenTheHourChanges(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "autonomator.schedule: \"20 9 * * *\"\n")
	p, long := pipelineOf(t, a), time.Now().AddDate(-1, 0, 0)
	n, clock := a.graph.automation("standup"), a.graph.clock()
	begun(t, p)
	left := func() int {
		t.Helper()
		now := time.Now()
		tick := occurrence.Observed{ID: now.String(), Type: occurrence.Ticked, At: now, Stream: theClock, Data: occurrence.Tick{At: now}.Data()}
		p.heard(theClock, p.runner.Change(theClock, streams.Read{At: now, Events: []occurrence.Observed{tick}}))
		p.sequencer.Going.Wait()
		return len(ok(n.history().runs.Listed())(t))
	}
	left()
	if _, err := n.history().runs.Append(history.Entry{Run: runstatus.Run{StartedAt: long, FinishedAt: &long, Outcome: runstatus.OutcomeSuccess}}); err != nil {
		t.Fatal(err)
	}
	if err := a.graph.writer.apply(&changeOf[*clockStream]{clock, func(n *clockStream) error { return n.woke.holds(time.Now()) }}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if left() != 1 {
			t.Fatal("dropped, and the hour hadn't changed")
		}
	}
	clock.hour.Store(new("2020-01-01T09"))
	if left() != 0 {
		t.Fatal("still kept once the hour changed")
	}
}
