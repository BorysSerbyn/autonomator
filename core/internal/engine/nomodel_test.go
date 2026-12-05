package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
)

// On backend none, LLM routines aren't scheduled and can't run, saying why;
// programs are scheduled as ever, and the backend asks for nothing.
func TestNoModelBackend(t *testing.T) {
	a := testApp(t)
	setSetting(t, a, "llm.backend", routines.NoBackend)
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(a.Layout.Routines(), 0o700)
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "standup.prompt"),
		[]byte("---\nautomator.schedule: \"20 9 * * 1-5\"\nautomator.outcome: {done: It went., nothingToDo: []}\n---\nGo."), 0o600); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	prog := "prog"
	if runtime.GOOS == "windows" {
		prog = "prog.cmd"
	}
	_ = os.WriteFile(filepath.Join(src, prog), []byte("#!/bin/sh\ntrue\n"), 0o755)
	desc := filepath.Join(src, programs.DescriptionFile)
	_ = os.WriteFile(desc, []byte("executable: ./"+prog+"\nwrites: false\nschedule: \"0 9 * * *\"\n"), 0o600)
	if _, err := programs.Add(a.Layout.Programs(), "backup", desc, false); err != nil {
		t.Fatal(err)
	}
	backup, err := a.Find("backup")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}

	jobs, problems, err := scheduledJobs(a)
	if err != nil {
		t.Fatal(err)
	}
	const why = "this install has no model backend (llm.backend is none)"
	if len(jobs) != 1 || jobs[0].Name != "backup" || !strings.Contains(problems["standup"], why) || len(problems) != 1 {
		t.Fatalf("jobs %+v, problems %v", jobs, problems)
	}
	standup, err := a.Find("standup")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CheckRun(standup, true); err == nil || !strings.Contains(err.Error(), why) ||
		!strings.Contains(err.Error(), "settings set llm.backend <claude-code|api|codex>") {
		t.Fatalf("an LLM routine's run: %v", err)
	}
	if err := a.CheckRun(backup, true); err != nil {
		t.Fatalf("a program's run: %v", err)
	}
	b, err := a.BackendReady()
	if err != nil || b.Problem != "" || b.SignIn != "" || !strings.Contains(b.Status(), "No model backend") {
		t.Fatalf("backend: %+v %v", b, err)
	}

	setSetting(t, a, "llm.backend", "claude-code")
	if a.NoModel() != nil {
		t.Fatal("a real backend has no model")
	}
}
