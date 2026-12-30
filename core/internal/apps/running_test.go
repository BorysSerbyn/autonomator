//go:build unix

package apps

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func TestWhatARunningScriptAnswers(t *testing.T) {
	for code, want := range map[string]struct{ running, failed bool }{"0": {true, false}, "1": {false, false}, "3": {false, true}} {
		if running, err := appRunningBy(t, "exit "+code).IsRunning(context.Background()); running != want.running || (err != nil) != want.failed {
			t.Errorf("answered %s: running %v, error %v", code, running, err)
		}
	}
}

func TestAskingWhetherAnAppIsRunningWritesNothing(t *testing.T) {
	d := appRunningBy(t, "exit 0")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "nowhere"))
	if running, err := d.IsRunning(context.Background()); !running || err != nil {
		t.Fatalf("running %v, error %v", running, err)
	}
}

func appRunningBy(t *testing.T, script string) Definition {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "running")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := programs.Checksum(path)
	if err != nil {
		t.Fatal(err)
	}
	return Definition{File: installation.NewFile("cal", filepath.Join(dir, "app.yaml"), "", ""), Running: path, Checksums: map[string]string{path: sum}}
}
