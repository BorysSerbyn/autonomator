package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestOnlyWhatComesDueOnAProviderPastItsLimitIsHeldBack(t *testing.T) {
	a := testApp(t)
	g, now := a.graph, time.Now()
	writePrompt(t, a, "brief", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	told(t, a)
	brief := g.automation("brief")
	addProvider(t, a, "other", map[string]string{"url": "https://api.anthropic.com"})
	past := func(provider string) string {
		t.Helper()
		over := usage.Report{Over: true, Reason: provider + " is past its limit"}
		if err := g.writer.apply(&changeOf[*providerNode]{g.provider(provider), func(n *providerNode) error {
			return n.usage.holds(stamped[measured]{measured{Report: over}, "", now})
		}}); err != nil {
			t.Fatal(err)
		}
		return over.Reason
	}
	comesDue := func() string { return brief.overBudget(occurrence.At("brief", occurrence.OnEvent, now), nil) }
	if why := comesDue(); why != "" {
		t.Fatalf("held back before the usage was read: %s", why)
	}
	past("other")
	if why := comesDue(); why != "" {
		t.Fatalf("held back by a provider it doesn't run on: %s", why)
	}
	reason := past(testProvider)
	if why := comesDue(); why != reason {
		t.Fatalf("what came due past the limit: %q", why)
	}
	for _, origin := range []string{occurrence.Manual, occurrence.CatchUp} {
		if why := brief.overBudget(occurrence.At("brief", origin, now), nil); why != "" {
			t.Fatalf("held back %s: %s", origin, why)
		}
	}
}
