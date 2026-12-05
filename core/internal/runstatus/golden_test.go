package runstatus

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func writeEverything(t *testing.T, path string) {
	t.Helper()
	local := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = local })
	steps := []error{
		Sync(path, map[string]Setup{
			"standup": {Enabled: true, NextRunAt: at(time.Hour)},
			"digest":  {Enabled: true},
			"paused":  {},
			"broken":  {Enabled: true, Problem: "its file doesn't parse"},
			"onkey":   {Enabled: true, Hook: true, Watcher: "keys", WatcherProblem: "keys is failing: boom"},
		}, t0),
		Record(path, "digest", Run{ID: "digest-1", Trigger: "schedule", StartedAt: t0, FinishedAt: at(time.Minute), Outcome: OutcomeFailed, Reason: "exit 1"}, t0),
		Record(path, "standup", Run{ID: "standup-1", StartedAt: t0, Outcome: OutcomeRunning, Deadline: at(10 * time.Minute)}, t0),
		SetSetup(path, []string{"Sign in to tracker"}, t0),
		SetWaiting(path, func() ([]Waiting, error) { return []Waiting{{ID: "n1", Title: "Approve"}}, nil }, t0),
		Heartbeat(path, t0, time.Minute),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestNoRemotesWritesWhatItAlwaysHas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	writeEverything(t, path)
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "no-remotes.json")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	want = bytes.Replace(want, []byte(`"schemaVersion": 1,`), []byte(`"schemaVersion": `+strconv.Itoa(SchemaVersion)+`,`), 1)
	if !bytes.Equal(got, want) {
		t.Errorf("run-status.json without remotes changed:\n%s\nwant:\n%s", got, want)
	}
}
