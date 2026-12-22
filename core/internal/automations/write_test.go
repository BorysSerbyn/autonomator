//go:build unix

package automations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

func source(t *testing.T, desc, body string) (path string, d Definition) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "hook.yaml")
	d, err := Parse("hello", path, desc)
	if err != nil {
		t.Fatal(err)
	}
	return path, d
}

func write(dir string, d Definition) error {
	staged, err := Stage(dir, d)
	if err == nil {
		err = Write(dir, d, staged)
	}
	return err
}

func TestAProgramRunsFromItsOwnCopy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "automations")
	from, d := source(t, "executable: ./prog\nwrites: true\nschedule: \"0 9 * * *\"\nsecrets:\n  - name: api-token\n", "echo original\n")
	if err := write(dir, d); err != nil {
		t.Fatal(err)
	}
	r, err := ReadIn(dir, "hello", &programs.Checksums{})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Program
	if filepath.Dir(p.Executable) != filepath.Join(Programs(dir), "hello") || r.Path() != filepath.Join(Programs(dir), "hello", ProgramFile) {
		t.Fatalf("runs %s (%s), not its copy", p.Executable, r.Path())
	}
	if !p.Writes || p.Secrets[0].Env != "API_TOKEN" || p.StopGrace != 5*time.Second {
		t.Fatalf("%+v", p)
	}
	before, _ := programs.Checksum(p.Executable)
	if err := os.WriteFile(filepath.Join(filepath.Dir(from), "prog"), []byte("#!/bin/sh\necho swapped\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(p.Executable); after != before {
		t.Fatal("the copy changed with the original")
	}
	if err := write(dir, d); err != nil {
		t.Fatal(err)
	}
	if after, _ := programs.Checksum(p.Executable); after == before {
		t.Fatal("writing it again didn't copy the new executable")
	}
	prompt, err := Parse("hello", "hello.prompt", "---\nautonomator.outcome: {done: d, nothingToDo: []}\n---\nGo.\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := write(dir, prompt); err != nil || Path(dir, "hello") != PromptPath(dir, "hello") {
		t.Fatalf("a prompt over a program: %v, %s", err, Path(dir, "hello"))
	}
	if r, err := ReadIn(dir, "hello", &programs.Checksums{}); err != nil || r.Program != nil {
		t.Fatalf("the program stayed beside the prompt: %+v %v", r, err)
	}
	if err := Delete(dir, "hello"); err != nil || isPrompt(dir, "hello") || isProgram(dir, "hello") {
		t.Fatalf("delete: %v", err)
	}
}

func TestAProgramThatCantRunIsNotWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "automations")
	from, d := source(t, "executable: ./prog\nwrites: false\n", "true\n")
	_ = os.Chmod(filepath.Join(filepath.Dir(from), "prog"), 0o644)
	if err := write(dir, d); err == nil || !strings.Contains(err.Error(), "chmod") {
		t.Fatalf("wrote a file that can't run: %v", err)
	}
	_, missing := source(t, "executable: ./nothing\nwrites: false\n", "true\n")
	if err := write(dir, missing); err == nil {
		t.Fatal("wrote a missing executable")
	}
	if names, _ := Names(dir); len(names) != 0 {
		t.Fatalf("a failed write left %v behind", names)
	}
}
