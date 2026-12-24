package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestTheDaemonUsesTheLoginShellsPATHAndKeepsItForCommands(t *testing.T) {
	dir := t.TempDir()
	readLoginShellPath = func() (string, error) { return dir, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	t.Setenv("PATH", os.Getenv("PATH"))
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx, servesNothing) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(a.Layout.LoginPath()); string(b) == dir {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the login shell's PATH was never kept for commands")
		}
	}
	if !strings.Contains(os.Getenv("PATH"), dir) {
		t.Fatalf("the daemon's PATH lacks the login shell's: %s", os.Getenv("PATH"))
	}
}
