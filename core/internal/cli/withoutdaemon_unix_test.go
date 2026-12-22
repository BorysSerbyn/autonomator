//go:build unix

package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestWithoutTheDaemonCommandsSaySoAndDoNothingElse(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.StopDaemon(cfg)
	if out := mustCLI(t, cfg, "status"); !strings.HasPrefix(out, "✗ core: the daemon isn't running") || strings.Count(out, "✗") != 1 || !strings.Contains(out, "autono doctor") {
		t.Fatalf("status: %q", out)
	}
	for _, args := range [][]string{{"status", "--check"}, {"doctor"}} {
		cliFails(t, cfg, "the daemon isn't running", args...)
		if out, _ := cli(t, cfg, args...); !strings.Contains(out, "    ✗ the daemon isn't running") || !strings.Contains(out, "fix: autono login-items start") || strings.Contains(out, "autono doctor") {
			t.Fatalf("%s: %q", args, out)
		}
	}
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", false)
	for _, args := range [][]string{{"run", "backup", "--dry-run"}, {"automations", "delete", "backup"}, {"automations", "pause", "backup"}, {"automations", "trust", "backup", "--check"},
		{"settings", "list"}, {"settings", "get", "llm.backend"}, {"streams", "show", "cal"}, {"apps", "show", "photos"}, {"memory", "list"}, {"remotes", "list"},
		{"templates", "list"}, {"templates", "outdated"}, {"auth", "login", "api"}, {"mcp", "tools", "notes"}} {
		cliFails(t, cfg, "the daemon isn't running", args...)
	}
	withDaemonLog(t, "")
	out := filepath.Join(t.TempDir(), "logs.zip")
	mustCLI(t, cfg, "automations", "logs", "backup", "--out", out)
	if source := readZip(t, out)["automation/automation.yaml"]; !strings.Contains(source, "executable: ./prog") {
		t.Fatalf("deleted, or missing from its logs, without the daemon: %q", source)
	}
}
