package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAQueuedRunIsNeverStuck(t *testing.T) {
	t0 := time.Now()
	if what, _ := runTrouble("b", runsRead{last: &runstatus.Run{StartedAt: t0, QueuedAt: &t0, Outcome: runstatus.OutcomeQueued}}, t0.Add(3*time.Hour)); !what.IsZero() {
		t.Fatalf("a run queued for hours: %s", what)
	}
}

func TestALongRunIsStuckOnlyPastItsOwnDeadline(t *testing.T) {
	t0 := time.Now()
	deadline := t0.Add(maxRunDuration + time.Hour)
	run := &runstatus.Run{StartedAt: t0, Outcome: runstatus.OutcomeRunning, Deadline: &deadline}
	if what, _ := runTrouble("sweep", runsRead{last: run}, t0.Add(maxRunDuration+time.Minute)); !what.IsZero() {
		t.Fatalf("within its own timeout: %s", what)
	}
	if what, _ := runTrouble("sweep", runsRead{last: run}, deadline.Add(stuckGrace+time.Minute)); !strings.Contains(what.String(), "is stuck") {
		t.Fatalf("past its deadline: %q", what)
	}
}
