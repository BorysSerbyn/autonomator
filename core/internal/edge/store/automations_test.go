//go:build unix

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func source(t *testing.T, desc, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hook.yaml")
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAProgramIsCopiedIntoItsFolder(t *testing.T) {
	store := Automations{Dir: filepath.Join(t.TempDir(), "automations")}
	desc := source(t, "executable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\nsecrets:\n  - name: api-token\n", "echo original\n")
	r, err := store.Add("hello", desc, false)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Program
	if filepath.Dir(p.Executable) != filepath.Join(automations.Programs(store.Dir), "hello") || r.Path() != filepath.Join(automations.Programs(store.Dir), "hello", automations.ProgramFile) {
		t.Fatalf("runs %s (%s), not its copy", p.Executable, r.Path())
	}
	if !p.Writes || p.Secrets[0].Env != "API_TOKEN" || p.StopGrace != 5*time.Second {
		t.Fatalf("%+v", p)
	}
	before, _ := programs.Checksum(p.Executable)
	if err := os.WriteFile(filepath.Join(filepath.Dir(desc), "prog"), []byte("#!/bin/sh\necho swapped\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(p.Executable); after != before {
		t.Fatal("the copy changed with the original")
	}
	if _, err := store.Add("hello", desc, false); err == nil {
		t.Fatal("added over an existing routine")
	}
	if _, err := store.Add("other", desc, true); err == nil {
		t.Fatal("updated a routine that doesn't exist")
	}
	if r, err = store.Add("hello", desc, true); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(r.Program.Executable); after == before {
		t.Fatal("an update didn't copy the new executable")
	}
	if _, err := store.Delete("hello"); err != nil || automations.Exists(automations.OnDisk, store.Dir, "hello") {
		t.Fatalf("delete: %v", err)
	}

	bad := source(t, "executable: ./prog\nwrites: false\n", "true\n")
	_ = os.Chmod(filepath.Join(filepath.Dir(bad), "prog"), 0o644)
	if _, err := store.Add("x", bad, false); err == nil || !strings.Contains(err.Error(), "chmod") {
		t.Fatalf("added a file that can't run: %v", err)
	}
	if _, err := store.Add("x", source(t, "executable: ./nothing\nwrites: false\n", "true\n"), false); err == nil {
		t.Fatal("added a missing executable")
	}
	if automations.Exists(automations.OnDisk, store.Dir, "x") {
		t.Fatal("a failed add left a routine behind")
	}
}

func TestAPromptNeedsAnOutcomeContractToBeAdded(t *testing.T) {
	store := Automations{Dir: filepath.Join(t.TempDir(), "automations")}
	if _, err := store.Write("bare", "x.prompt", []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), false); err == nil || !strings.Contains(err.Error(), "outcome") {
		t.Fatalf("added a prompt without a contract: %v", err)
	}
	if err := os.MkdirAll(store.Prompts(), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(store.Prompts(), "bare.prompt"), []byte("---\nautonomator.on: {stream: inbox}\n---\nGo.\n"), 0o600)
	if older, err := automations.Read(automations.OnDisk, store.Dir, "bare"); err != nil || older.Prompt.Outcome.Declared() {
		t.Fatalf("an older prompt without a contract: %+v %v", older, err)
	}
	r, err := store.Write("ok", "x.prompt", []byte("---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: d, nothingToDo: []}\n---\nGo.\n"), false)
	if err != nil || r.Path() != filepath.Join(store.Prompts(), "ok.prompt") || r.On == nil {
		t.Fatalf("written: %+v %v", r, err)
	}
}
