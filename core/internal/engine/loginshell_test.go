package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestTheDaemonUsesTheLoginShellsPATHAndKeepsItForCommands(t *testing.T) {
	dir := t.TempDir()
	readLoginShellPath = func() (string, error) { return dir, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	t.Setenv("PATH", os.Getenv("PATH"))
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	waitUntil(t, "the login shell's PATH kept for commands", func() bool {
		b, _ := os.ReadFile(a.Layout.LoginPath())
		return string(b) == dir
	})
	if !strings.Contains(os.Getenv("PATH"), dir) {
		t.Fatalf("the daemon's PATH lacks the login shell's: %s", os.Getenv("PATH"))
	}
}
