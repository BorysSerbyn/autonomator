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

func TestARunningCheckThatDoesntAnswerKeepsTheLastAnswer(t *testing.T) {
	answer := filepath.Join(t.TempDir(), "answer")
	d := appRunningBy(t, "exit \"$(cat '"+answer+"')\"")
	check := func(code string, running, failed bool) {
		t.Helper()
		if err := os.WriteFile(answer, []byte(code), 0o600); err != nil {
			t.Fatal(err)
		}
		var reloaded RunningChecks
		got, err := reloaded.Check(context.Background(), d)
		if got != running || (err != nil) != failed {
			t.Fatalf("answered %s: running %v, error %v", code, got, err)
		}
	}
	check("3", false, true)
	check("0", true, false)
	check("3", true, false)
	check("1", false, false)
	check("3", false, false)
	kept := runningKept
	runningKept = 0
	t.Cleanup(func() { runningKept = kept })
	check("3", false, true)
}

func TestAskingWhetherAnAppIsRunningWritesNothing(t *testing.T) {
	d := appRunningBy(t, "exit 0")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "nowhere"))
	var checks RunningChecks
	if running, err := checks.Check(context.Background(), d); !running || err != nil {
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
