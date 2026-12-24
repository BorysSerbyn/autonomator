//go:build unix

package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestChangesThatCameBeforeAReporterReadAreAllTold(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"one", "two"} {
		trustedProgram(t, a, name, "", "true\n")
	}
	g, judged := a.graph, newJudging(a.graph, nil)
	g.judged = judged
	tell := func() {
		for _, h := range g.ownHooks() {
			if h.Name == notifyingOfStatusChanges {
				if err := g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now())}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	ended := func(name string, outcome runstatus.Outcome) {
		now := time.Now()
		recordRun(a, occurrence.At(name, occurrence.OnEvent, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: outcome})
		if err := judged.judge(); err != nil {
			t.Fatal(err)
		}
	}
	ended("one", runstatus.OutcomeSuccess)
	tell()
	ended("one", runstatus.OutcomeFailed)
	ended("two", runstatus.OutcomeFailed)
	ended("one", runstatus.OutcomeSuccess)
	tell()
	tell()
	var told []string
	for _, n := range notificationsOf(t, a) {
		told = append(told, n.Title)
	}
	if want := []string{"one failed", "two failed", "one recovered"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
}
