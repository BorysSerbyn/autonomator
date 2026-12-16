package cli

import (
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestWithoutTheSchedulerCommandsSaySoAndDoNothingElse(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	if out := mustCLI(t, cfg, "status"); !strings.Contains(out, "- the scheduler isn't running") || strings.Count(out, "\n- ") != 1 {
		t.Fatalf("status: %q", out)
	}
	cliFails(t, cfg, "1 problem", "doctor")
	out, _ := cli(t, cfg, "doctor")
	if !strings.Contains(out, "✗ the scheduler isn't running") || !strings.Contains(out, "fix: autono login-items start") || strings.Count(out, "✗") != 1 {
		t.Fatalf("doctor: %q", out)
	}
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", false)
	for _, args := range [][]string{{"run", "backup", "--dry-run"}, {"automations", "delete", "backup"}} {
		cliFails(t, cfg, "the scheduler isn't running", args...)
	}
	if _, err := a.Runnable("backup"); err != nil {
		t.Fatalf("deleted without the scheduler: %v", err)
	}
}
