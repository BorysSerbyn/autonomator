//go:build unix

package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestOnlyWhatComesDueOnAProviderPastItsLimitIsHeldBack(t *testing.T) {
	a := testApp(t)
	g, now := a.graph, time.Now()
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	worked(t, a.TrustNow(writePrompt(t, a, "brief", "autonomator.schedule: \"0 0 1 1 *\"\nautonomator.each-run: stands-alone\nautonomator.outcome: {done: Done, nothingToDo: []}\n").Name()))
	told(t, a)
	brief := g.automation("brief")
	addProvider(t, a, "other", map[string]string{"url": "https://api.anthropic.com"})
	past := func(provider string) string {
		t.Helper()
		over := usage.Report{Over: true, Reason: provider + " is past its limit"}
		if err := g.apply(&changeOf[*providerNode]{g.provider(provider), func(w looper.Write, n *providerNode) error {
			return n.usage.Holds(w, stamped[measured]{measured{Report: over}, "", now})
		}}); err != nil {
			t.Fatal(err)
		}
		return over.Reason
	}
	due, w := now.Add(-time.Hour), listening{t, a}
	comesDue := func() string {
		t.Helper()
		due = due.Add(time.Minute)
		_ = w.comesDue("brief", due)
		hearsWhatRan(a, "brief")
		switch last := brief.lastRun(); {
		case last == nil:
			t.Fatal("it left no run")
		case last.Outcome == runstatus.OutcomeSkipped:
			return last.Reason
		case last.Outcome != runstatus.OutcomeSuccess:
			t.Fatalf("it ran as %+v", last)
		}
		return ""
	}
	if why := comesDue(); why != "" {
		t.Fatalf("held back before the usage was read: %s", why)
	}
	past("other")
	if why := comesDue(); why != "" {
		t.Fatalf("held back by a provider it doesn't run on: %s", why)
	}
	reason := past(brief.provider().name)
	if why := comesDue(); why != reason {
		t.Fatalf("what came due past the limit: %q", why)
	}
	if err := w.runs("brief"); err != nil || brief.lastRun().Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("held back by hand: %v", err)
	}
	worked(t, a.change(&catchUpRequested{Name: "brief", At: time.Now()}))
	worked(t, a.graph.inside().Does(brief.catchesUpOnItsGaps()))
	a.graph.Going.Wait()
	if last := brief.history().newest(func(e history.Entry) bool { return e.Origin == occurrence.CatchUp }); last == nil || last.Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("held back a catch-up: %+v", last)
	}
}
