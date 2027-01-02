package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
		tells(p, clockTicks, occurrence.Tick{At: now})
		p.sequencer.Going.Wait()
		return len(ok(n.history().runs().Listed())(t))
	}
	left()
	sets(a.graph, func(w state.Write) {
		ok(n.history().files(w, history.Entry{Run: runstatus.Run{StartedAt: long, FinishedAt: &long, Outcome: runstatus.OutcomeSuccess}}))(t)
	})
	if err := a.graph.writer.apply(&changeOf[*clockStream]{clock, func(w state.Write, n *clockStream) error { return n.woke.Holds(w, time.Now()) }}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if left() != 1 {
			t.Fatal("dropped, and the hour hadn't changed")
		}
	}
	sets(a.graph, func(w state.Write) { clock.hour.Store(w, new("2020-01-01T09")) })
	if left() != 0 {
		t.Fatal("still kept once the hour changed")
	}
}
