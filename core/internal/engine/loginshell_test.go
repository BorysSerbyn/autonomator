package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestTheDaemonUsesTheLoginShellsPATHAndKeepsItForCommands(t *testing.T) {
	dir := t.TempDir()
	readLoginShellPath = func() (string, error) { return dir, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	t.Setenv("PATH", os.Getenv("PATH"))
	a := NewApp(LayoutOf(filepath.Join(t.TempDir(), "config.yaml")), secrets.NewMemory())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx, nil) }()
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

func TestACLIInstalledWhileTheAppRunsIsFoundThroughTheLoginShell(t *testing.T) {
	installed := filepath.SplitList(os.Getenv("PATH"))[0]
	t.Setenv("PATH", t.TempDir())
	a := testApp(t)
	if err := errors.Join((settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "claude-code"), a.graph.settle(t.Context())); err != nil {
		t.Fatal(err)
	}
	b := a.graph.backend()
	if err := sensedNow(a, b, readBackend); err != nil {
		t.Fatal(err)
	}
	if missing := evaluating.Now(a.graph.backendsCLIIsMissing()); !missing || b.reading.Load().state.Problem.IsZero() {
		t.Fatalf("missing %v, %+v", missing, b.reading.Load().state)
	}
	readLoginShellPath = func() (string, error) { return installed, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	d := &daemon{live: a.graph}
	is, err := (&backendAct{}).act(t.Context(), d, nil)
	if missing := evaluating.Now(a.graph.backendsCLIIsMissing()); err != nil || missing || !is.(BackendState).Problem.IsZero() {
		t.Fatalf("asked for once it's installed: missing %v, %+v, %v", missing, is, err)
	}
}

func TestConnectingMCPFindsACLIInAFolderNewToThePATH(t *testing.T) {
	installed := filepath.SplitList(os.Getenv("PATH"))[0]
	t.Setenv("PATH", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	readLoginShellPath = func() (string, error) { return installed, nil }
	run := claudecode.Run
	claudecode.Run = func(context.Context, string, ...string) error { return errors.New("claude was found") }
	t.Cleanup(func() {
		readLoginShellPath, claudecode.Run = func() (string, error) { return "", nil }, run
	})
	a := testApp(t)
	if err := (mcp.Endpoint{URL: "http://127.0.0.1:1/mcp", Token: "token"}).Save(a.Layout.MCPEndpoint()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ownOf(a).ConnectMCP(t.Context()); err == nil || !strings.Contains(err.Error(), "claude was found") {
		t.Fatalf("connecting: %v", err)
	}
}
