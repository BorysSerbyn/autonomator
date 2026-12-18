package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
)

func TestWithoutTheDaemonCommandsSaySoAndDoNothingElse(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	if out := mustCLI(t, cfg, "status"); !strings.Contains(out, "✗ the daemon isn't running") || strings.Count(out, "✗") != 1 {
		t.Fatalf("status: %q", out)
	}
	for _, args := range [][]string{{"status", "--check"}, {"doctor"}} {
		cliFails(t, cfg, "1 problem", args...)
		if out, _ := cli(t, cfg, args...); !strings.Contains(out, "✗ the daemon isn't running") || !strings.Contains(out, "fix: autono login-items start") || strings.Count(out, "✗") != 1 {
			t.Fatalf("%s: %q", args, out)
		}
	}
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "true\n", false)
	for _, args := range [][]string{{"run", "backup", "--dry-run"}, {"automations", "delete", "backup"}} {
		cliFails(t, cfg, "the daemon isn't running", args...)
	}
	if _, err := a.Runnable("backup"); err != nil {
		t.Fatalf("deleted without the daemon: %v", err)
	}
}

func TestStatusOfOneThingAtEachDetail(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddProgram(t, a, "notes", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", false)
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "automations", "resume", "backup")
	mustCLI(t, cfg, "automations", "resume", "notes")
	whole := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all")
	if whole.Health != runstatus.HealthError || whole.ValidUntil != nil || !slices.ContainsFunc(whole.Nodes, func(n runstatus.Node) bool {
		return n.Key == "automation:notes" && n.Health == runstatus.HealthError
	}) || whole.Nodes[0].Key != "core" || !slices.Contains(whole.Nodes[0].Below, "automation:backup") {
		t.Fatalf("status --detail all: %+v", whole)
	}
	one := cliJSON[runstatus.Status](t, cfg, "status", "backup", "--detail", "all")
	if one.Health != runstatus.HealthOK || len(one.Entries) != 1 || one.Entries[0].Name != "backup" || len(one.Reasons) != 0 || one.Nodes[0].Key != "automation:backup" {
		t.Fatalf("status backup --detail all: %+v", one)
	}
	line := cliJSON[runstatus.Status](t, cfg, "status", "notes", "--detail", "line")
	if line.Health != runstatus.HealthError || line.Reasons != nil || line.Nodes != nil || line.ValidUntil == nil {
		t.Fatalf("status notes --detail line: %+v", line)
	}
	if out := mustCLI(t, cfg, "status", "--detail", "line"); !strings.Contains(out, "\n- notes isn't trusted") {
		t.Fatalf("status --detail line: %q", out)
	}
	if out := mustCLI(t, cfg, "status", "notes"); !strings.Contains(out, "fix: ") {
		t.Fatalf("status notes: %q", out)
	}
	cliFails(t, cfg, "nothing called nosuch", "status", "nosuch")
	cliFails(t, cfg, "--detail", "status", "--detail", "most")
}
