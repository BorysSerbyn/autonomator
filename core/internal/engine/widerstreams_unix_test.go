//go:build unix

package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOneWriteOfFourThingsAHookHearsRunsItOnce(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "sheet", "schedule: \"0 9 * * *\"\n", "true\n")
	g := begun(t, newPipeline(t.Context(), a)).a.graph
	n, ran := g.automation("sheet"), hooksThatRan(t, g)
	must(t, g.writer.apply(&changeOf[*automation]{n, func(n *automation) error {
		for _, piece := range []string{partOf(n.Key(), itsPlace), partOf(n.Key(), theJobs), partOf(n.history().Key(), theRuns), partOf(n.history().Key(), theUnfiled)} {
			g.writer.says(change{piece, whoeverNamesIt})
		}
		return nil
	}}))
	g.sequencer.Going.Wait()
	if times := len(slices.DeleteFunc(ran(), func(name string) bool { return name != n.runsMissed.Name() })); times != 1 {
		t.Fatalf("it ran %d times", times)
	}
}

func TestATickRunsNothingOfAnAutomationThatOwesNothing(t *testing.T) {
	a := testApp(t)
	for i := range 3 {
		trustedProgram(t, a, fmt.Sprint("sheet-", i), "schedule: \"0 9 * * *\"\n", "true\n")
	}
	p := begun(t, newPipeline(t.Context(), a))
	tick, now := ticksOn(t, p), time.Date(2030, 1, 1, 12, 0, 0, 0, time.Local)
	tick(now)
	ran := hooksThatRan(t, p.a.graph)
	tick(now.Add(time.Second))
	p.sequencer.Going.Wait()
	for _, name := range ran() {
		if strings.Contains(name, "missed") || strings.HasPrefix(name, "turn away") || strings.HasPrefix(name, "catch up") {
			t.Errorf("it ran: %s", name)
		}
	}
}
