//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func programSource(t *testing.T, desc, body string) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+body), 0o755))
	path := filepath.Join(dir, programs.DescriptionFile)
	must(t, os.WriteFile(path, []byte(desc), 0o600))
	return path
}

func TestProgramCommands(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	desc := programSource(t, "description: Backs up my notes\nexecutable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\n"+
		"secrets:\n  - name: api-token\n", "echo \"args: $*\"\necho 'Copied 3 files' > \"$PA_RESULT\"\n")
	for want, args := range map[string][]string{
		"":                {"routines", "create", "backup", "--kind", "program", "--from", "-"},
		"--kind llm, but": {"routines", "create", "backup", "--kind", "llm", "--from", desc},
		"can't tell":      {"routines", "create", "backup", "--from", filepath.Join(t.TempDir(), "backup.txt")},
		"already exists":  {"routines", "create", "standup", "--kind", "program", "--from", desc},
	} {
		cliFails(t, cfg, want, args...)
	}
	if added := cliJSON[RoutineChange](t, cfg, "routines", "create", "backup", "--from", desc); added.Kind != "program" || *added.Enabled {
		t.Fatalf("%+v", added)
	}
	if llm := cliJSON[[]engine.HookView](t, cfg, "routines", "list", "--kind", "llm"); len(llm) != 1 || llm[0].Name != "standup" {
		t.Fatalf("routines list --kind llm: %+v", llm)
	}
	if show := cliJSON[engine.HookView](t, cfg, "routines", "show", "backup"); show.Program == nil || show.Program.Secrets[0].Env != "API_TOKEN" || show.Trusted {
		t.Fatalf("%+v", show)
	}
	cliFails(t, cfg, `unknown setting "routines.backup.effort"`, "settings", "set", "routines.backup.effort", "high")
	cliFails(t, cfg, "not trusted", "run", "backup", "--dry-run")
	if review := cliJSON[engine.HookView](t, cfg, "routines", "trust", "backup", "--check"); review.Program == nil || review.Program.Checksum == "" {
		t.Fatalf("%+v", review)
	}
	cliSays(t, cfg, "Resumed backup", "routines", "trust", "backup", "--yes", "--resume")
	cliFails(t, cfg, "", "run", "backup")
	must(t, enginetest.Secrets.Set(engine.SecretKey("program", "backup", "api-token"), "tok"))
	if ran := cliJSON[RunOutput](t, cfg, "run", "backup", "--dry-run"); ran.Program == nil || !strings.Contains(ran.Program.Output, "args: --dry-run") {
		t.Fatalf("%+v", ran)
	}
	if ran := cliJSON[RunOutput](t, cfg, "run", "backup"); ran.Program.Summary != "Copied 3 files" {
		t.Fatalf("%+v", ran.Program)
	}
	cliFails(t, cfg, "--since", "runs", "backup", "--since", "soon")
	if runs := cliJSON[history.RunsPage](t, cfg, "runs", "backup", "--since", "1h").Runs; len(runs) == 0 || runs[0].Reason != "Copied 3 files" {
		t.Fatalf("%+v", runs)
	}
	cliFails(t, cfg, "description file's path", "routines", "update", "backup", "--from", "-")
	mustCLI(t, cfg, "routines", "delete", "backup")
	if _, err := enginetest.Secrets.Get(engine.SecretKey("program", "backup", "api-token")); err == nil {
		t.Fatal("its secret outlived it")
	}
}
