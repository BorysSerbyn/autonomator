package runstatus

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := t0.Add(d); return &t }

func ran(t *testing.T, path, name string) Entry {
	t.Helper()
	f, err := LoadFacts(path)
	if err != nil {
		t.Fatal(err)
	}
	return Entry{Name: name, Ran: f.Ran(name)}
}

func TestAQueuedRunIsNeverStuckAndARestartFailsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-facts.json")
	_ = Record(path, "b", Run{StartedAt: t0, QueuedAt: &t0, Outcome: OutcomeQueued})
	if what, _ := ran(t, path, "b").RunTrouble(t0.Add(3 * time.Hour)); !what.IsZero() {
		t.Fatalf("a run queued for hours: %s", what)
	}
	marked, _ := MarkInterrupted(path, t0.Add(time.Minute), func(string, Run) bool { return true })
	if r, ok := marked["b"]; !ok || r.Outcome != OutcomeFailed || !strings.Contains(r.Reason, "waited for its turn") {
		t.Fatalf("a run left queued by a restart: %+v", marked)
	}
	if what, _ := ran(t, path, "b").RunTrouble(t0.Add(time.Hour)); what.String() != "b failed" {
		t.Fatalf("the interrupted run: %q", what)
	}
}

func TestALongRunIsStuckOnlyPastItsOwnDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-facts.json")
	_ = Record(path, "sweep", Run{StartedAt: t0, Outcome: OutcomeRunning, Deadline: at(MaxRunDuration + time.Hour)})
	e := ran(t, path, "sweep")
	if what, _ := e.RunTrouble(t0.Add(MaxRunDuration + time.Minute)); !what.IsZero() {
		t.Fatalf("within its own timeout: %s", what)
	}
	if what, _ := e.RunTrouble(t0.Add(MaxRunDuration + time.Hour + StuckGrace + time.Minute)); !strings.Contains(what.String(), "is stuck") {
		t.Fatalf("past its deadline: %q", what)
	}
}

func TestOwnStatusLeavesTheRemotesOut(t *testing.T) {
	s := &Status{Entries: []Entry{{Name: "standup", Enabled: true}}, Remotes: []Remote{{Name: "homelab"}},
		Reasons: []Reason{{Target: Target{Action: "show-remotes", Remote: "homelab"}, Text: "homelab can't be reached", Health: HealthError}}}
	if own := s.Own(); own.Health != HealthOK || len(own.Reasons) != 0 || own.Remotes != nil || s.verdict() != HealthError {
		t.Fatalf("own status: %+v", own)
	}
}
