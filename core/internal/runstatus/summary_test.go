package runstatus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAWriteDropsASummaryAnOlderSchedulerLeft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	if err := os.WriteFile(path, []byte(`{"schemaVersion":3,"health":"ok","summary":"No routines enabled","entries":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Sync(path, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || strings.Contains(string(b), "No routines enabled") {
		t.Fatalf("the former summary was carried forward: %s %v", b, err)
	}
}
