//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
)

func programSource(t *testing.T, desc, body string) string {
	t.Helper()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+body), 0o755))
	path := filepath.Join(dir, "routine.yaml")
	must(t, os.WriteFile(path, []byte(desc), 0o600))
	return path
}

func TestProgramCommands(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	desc := programSource(t, "description: Backs up my notes\nexecutable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\n"+
		"secrets:\n  - name: api-token\n", "printf 'args:'; printf ' [%s]' \"$@\"; echo\necho 'copying' >&2\necho 'Copied 3 files' > \"$PA_RESULT\"\n")
	for want, args := range map[string][]string{
		"already exists": {"automations", "create", "standup", "--from", desc},
		"--kind llm":     {"automations", "create", "backup", "--kind", "llm", "--from", desc},
	} {
		cliFails(t, cfg, want, args...)
	}
	if added := cliJSON[Change](t, cfg, "routines", "add", "backup", "--from", desc); *added.Enabled {
		t.Fatalf("%+v", added)
	}
	if list := cliJSON[[]views.HookView](t, cfg, "routines", "list"); len(list) != 2 || list[0].Called != "program" || list[1].Called != "prompt" {
		t.Fatalf("automations list: %+v", list)
	}
	if show := cliJSON[views.HookView](t, cfg, "routines", "show", "backup"); show.Program == nil || show.Program.Secrets[0].Env != "API_TOKEN" || show.Trusted {
		t.Fatalf("%+v", show)
	}
	cliFails(t, cfg, `unknown setting "automations.backup.effort"`, "settings", "set", "automations.backup.effort", "high")
	cliFails(t, cfg, "not trusted", "run", "backup", "--dry-run")
	if review := cliJSON[views.HookView](t, cfg, "routines", "trust", "backup", "--check"); review.Program == nil || review.Program.Checksum == "" {
		t.Fatalf("%+v", review)
	}
	cliSays(t, cfg, "Resumed backup", "routines", "trust", "backup", "--yes", "--resume")
	cliFails(t, cfg, "", "run", "backup")
	key := engine.SecretKey("program", "backup", "api-token")
	must(t, enginetest.Secrets.Set(key, "tok"))
	t.Cleanup(func() { _ = enginetest.Secrets.Delete(key) })
	enginetest.FilesChanged(t, a)
	if ran := cliJSON[RunOutput](t, cfg, "run", "backup", "--dry-run"); ran.Program == nil || !strings.Contains(ran.Program.Output, "args: [--dry-run]\n") {
		t.Fatalf("%+v", ran)
	}
	if ran := cliJSON[RunOutput](t, cfg, "run", "backup", "--dry-run", "--extra", `--only "my notes"`); !strings.Contains(ran.Program.Output, "args: [--dry-run] [--only] [my notes]\n") {
		t.Fatalf("%+v", ran.Program)
	}
	if ran := cliJSON[RunOutput](t, cfg, "run", "backup"); ran.Program.Summary != "Copied 3 files" {
		t.Fatalf("%+v", ran.Program)
	}
	if out, err := cli(t, cfg, "run", "backup"); err != nil || !strings.Contains(out, "copying") {
		t.Fatalf("its output didn't come back as it ran: %v\n%s", err, out)
	}
	cliFails(t, cfg, "--since", "runs", "backup", "--since", "soon")
	mustCLI(t, cfg, "run", "backup", "--extra", "--fast")
	runs := cliJSON[history.RunsPage](t, cfg, "runs", "backup", "--since", "1h").Runs
	if len(runs) == 0 || runs[0].Reason != "Copied 3 files" {
		t.Fatalf("%+v", runs)
	}
	if e := cliJSON[history.Entry](t, cfg, "runs", "show", runs[0].ID); e.Extra != "--fast" || !strings.Contains(e.Program.Output, "[--fast]") {
		t.Fatalf("the run's record lacks what it was run with: %+v", e)
	}
	cliFails(t, cfg, "from its file's path", "routines", "update", "backup", "--from", "-")
	mustCLI(t, cfg, "routines", "delete", "backup")
	if _, err := enginetest.Secrets.Get(engine.SecretKey("program", "backup", "api-token")); err == nil {
		t.Fatal("its secret outlived it")
	}
}
