package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestOnlyWhatComesDueIsHeldBackPastTheLimit(t *testing.T) {
	a := testApp(t)
	g, now := a.graph, time.Now()
	for _, origin := range []string{occurrence.OnEvent, occurrence.Manual, occurrence.CatchUp} {
		if why := g.overBudget(occurrence.At("r", origin, now), nil); why != "" {
			t.Fatalf("held back %s before the usage was read: %s", origin, why)
		}
	}
	n := g.backend()
	over := usage.Report{Over: true, Reason: "the Claude plan's 5-hour usage is at 95%"}
	if err := g.writer.apply(&changeOf[*backendNode]{n, func(n *backendNode) error {
		return n.usage.holds(stamped[measured]{measured{Report: over}, "", now})
	}}); err != nil {
		t.Fatal(err)
	}
	if why := g.overBudget(occurrence.At("r", occurrence.OnEvent, now), nil); why != over.Reason {
		t.Fatalf("what came due past the limit: %q", why)
	}
	for _, origin := range []string{occurrence.Manual, occurrence.CatchUp} {
		if why := g.overBudget(occurrence.At("r", origin, now), nil); why != "" {
			t.Fatalf("held back %s: %s", origin, why)
		}
	}
}
