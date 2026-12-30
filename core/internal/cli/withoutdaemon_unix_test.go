//go:build unix

package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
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
		{"settings", "list"}, {"settings", "get", "history.max-runs"}, {"streams", "show", "cal"}, {"apps", "show", "photos"}, {"datasets", "files", "list", "notes"}, {"memory", "list"}, {"remotes", "list"},
		{"templates", "list"}, {"templates", "outdated"}, {"auth", "login", "anthropic"}, {"mcp", "tools", "notes"},
		{"automations", "logs", "backup"}, {"runs"}, {"runs", "show", "backup/2026-12-01T090000Z"}} {
		cliFails(t, cfg, "the daemon isn't running", args...)
	}
	if _, err := os.Stat(automations.Path(a.Layout.Automations(), "backup")); err != nil {
		t.Fatalf("deleted without the daemon: %v", err)
	}
}
