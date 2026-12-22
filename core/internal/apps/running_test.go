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
	dir := t.TempDir()
	answer := filepath.Join(dir, "answer")
	script := filepath.Join(dir, "running")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit \"$(cat '"+answer+"')\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := programs.Checksum(script)
	if err != nil {
		t.Fatal(err)
	}
	d := Definition{File: installation.NewFile("cal", filepath.Join(dir, "app.yaml"), "", ""), Running: script, Checksums: map[string]string{script: sum}}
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
