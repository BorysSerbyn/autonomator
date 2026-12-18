package runstatus

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := t0.Add(d); return &t }

func TestAQueuedRunIsNeverStuck(t *testing.T) {
	e := Entry{Name: "b", Ran: Ran{LastRun: &Run{StartedAt: t0, QueuedAt: &t0, Outcome: OutcomeQueued}}}
	if what, _ := e.RunTrouble(t0.Add(3 * time.Hour)); !what.IsZero() {
		t.Fatalf("a run queued for hours: %s", what)
	}
}

func TestALongRunIsStuckOnlyPastItsOwnDeadline(t *testing.T) {
	e := Entry{Name: "sweep", Ran: Ran{LastRun: &Run{StartedAt: t0, Outcome: OutcomeRunning, Deadline: at(MaxRunDuration + time.Hour)}}}
	if what, _ := e.RunTrouble(t0.Add(MaxRunDuration + time.Minute)); !what.IsZero() {
		t.Fatalf("within its own timeout: %s", what)
	}
	if what, _ := e.RunTrouble(t0.Add(MaxRunDuration + time.Hour + StuckGrace + time.Minute)); !strings.Contains(what.String(), "is stuck") {
		t.Fatalf("past its deadline: %q", what)
	}
}

func TestOwnStatusLeavesTheRemotesOut(t *testing.T) {
	s := &Status{Entries: []Entry{{Name: "standup", Enabled: true}}, Remotes: []Remote{{Name: "homelab"}}, PendingAcknowledgements: 3,
		Reasons: []Reason{{Target: Target{Action: "show-remotes", Remote: "homelab"}, Text: "homelab can't be reached", Health: HealthError}}}
	if own := s.Own(1); own.Health != HealthOK || len(own.Reasons) != 0 || own.Remotes != nil || own.PendingAcknowledgements != 1 || s.verdict() != HealthError {
		t.Fatalf("own status: %+v", own)
	}
}
