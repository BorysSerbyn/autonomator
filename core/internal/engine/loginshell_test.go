package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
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
	addProvider(t, a, "claude-code", nil)
	pipelineOf(t, a)
	missing := func() bool { return evaluating.Now(a.graph.aProvidersCLIIsMissing()) }
	n := a.graph.provider("claude-code")
	if err := a.graph.run(t.Context(), n.checker); err != nil || !missing() || n.reading.Load().state.Problem.IsZero() {
		t.Fatalf("missing %v, %+v, %v", missing(), n.reading.Load(), err)
	}
	offered := func() ProviderOffer {
		all := a.graph.providerOffers(t.Context()).Each
		return all[slices.IndexFunc(all, func(o ProviderOffer) bool { return o.Name == "codex" })]
	}
	if !offered().NotInstalled {
		t.Fatal("Codex is offered as installed")
	}
	readLoginShellPath = func() (string, error) { return installed, nil }
	t.Cleanup(func() { readLoginShellPath = func() (string, error) { return "", nil } })
	if offered().NotInstalled {
		t.Error("Codex isn't found once it's installed")
	}
	t.Setenv("PATH", t.TempDir())
	readLoginShellPath = func() (string, error) { return installed + string(filepath.ListSeparator) + t.TempDir(), nil }
	is, err := a.graph.checksProviders(t.Context(), "claude-code")
	if err != nil || missing() || len(is[0].Problems) != 0 {
		t.Fatalf("asked for once it's installed: missing %v, %+v, %v", missing(), is, err)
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
