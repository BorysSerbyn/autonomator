package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWhatIsPastItsKeepingGoesWhenTheHourChanges(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "autonomator.schedule: \"20 9 * * *\"\n")
	p, long := pipelineOf(t, a), time.Now().AddDate(-1, 0, 0)
	n, hour := a.graph.automation("standup"), known(a.graph, &theHour{})
	if _, err := n.automator.file(history.Entry{Run: runstatus.Run{StartedAt: long, FinishedAt: &long, Outcome: runstatus.OutcomeSuccess}}); err != nil {
		t.Fatal(err)
	}
	a.graph.loop.onEachChange(func(changed []string, _ bool) func(context.Context) error {
		return p.heardChanges(t.Context(), changed)
	}, p.runAndWait)
	left := func() int {
		t.Helper()
		if err := a.graph.run(t.Context(), a.graph.hook("read what hour it is")); err != nil {
			t.Fatal(err)
		}
		p.disp.Wait()
		return len(ok(n.automator.runs.Listed())(t))
	}
	if left() != 1 {
		t.Fatal("dropped, and the hour hadn't changed")
	}
	hour.is.Store(new("2020-01-01T09"))
	if left() != 0 {
		t.Fatal("still kept once the hour changed")
	}
}
