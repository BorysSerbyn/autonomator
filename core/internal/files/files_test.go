package files

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAFileIsReadFromTheDiskOnlyUntilItIsDropped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "streams", "cal", "stream.yaml")
	c := New()
	if names, err := c.Folders(filepath.Join(dir, "streams")); err != nil || len(names) != 0 {
		t.Fatalf("before: %q, %v", names, err)
	}
	write(t, path, "one")
	if raw, _, _ := c.Read(path); string(raw) != "one" {
		t.Fatalf("first read: %q", raw)
	}
	write(t, path, "two")
	raw, hash, _ := c.Read(path)
	names, _ := c.Folders(filepath.Join(dir, "streams"))
	if string(raw) != "one" || hash != Hash([]byte("one")) || len(names) != 0 {
		t.Fatalf("read again before a drop: %q, %v", raw, names)
	}
	c.Drop(path)
	raw, _, _ = c.Read(path)
	names, _ = c.Folders(filepath.Join(dir, "streams"))
	if string(raw) != "two" || !slices.Equal(names, []string{"cal"}) {
		t.Fatalf("after a drop: %q, %q", raw, names)
	}
}

func TestAChecksumIsKeptUntilItsFileIsDropped(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "watch")
	write(t, exe, "echo one")
	c := New()
	first, err := c.Sum(exe)
	write(t, exe, "echo two")
	if again, _ := c.Sum(exe); err != nil || again != first {
		t.Fatalf("summed again before a drop: %v", err)
	}
	c.Drop(dir)
	if again, _ := c.Sum(exe); again != Hash([]byte("echo two")) {
		t.Fatal("a drop of its folder kept the old sum")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAParseIsKeptUntilAFileItReadIsDropped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "automations", "prompts", "triage.prompt")
	write(t, path, "one")
	c := New()
	parses := 0
	parse := func() (string, error) {
		parses++
		raw, _, err := c.Read(path)
		return string(raw), err
	}
	at := filepath.Join(dir, "automations")
	for range 2 {
		if v, _ := Parsed(c, at, "triage", parse); v != "one" || parses != 1 {
			t.Fatalf("asked again: %q after %d parses", v, parses)
		}
	}
	write(t, path, "two")
	c.Drop(path)
	if v, _ := Parsed(c, at, "triage", parse); v != "two" || parses != 2 {
		t.Fatalf("after its file was dropped: %q after %d parses", v, parses)
	}
	c.Drop(path)
	if v, _ := Parsed(c, at, "triage", func() (string, error) { c.DropAll(); return "stale", nil }); v != "stale" {
		t.Fatalf("a parse that saw a drop: %q", v)
	}
	if v, _ := Parsed(c, at, "triage", parse); v != "two" || parses != 3 {
		t.Fatalf("a parse a drop overtook was kept: %q after %d parses", v, parses)
	}
}

func TestTheCacheHoldsOnlyWhatMatchesTheDisk(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	c := New()
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Put(path, []byte("one"))
	_, _ = c.Files(dir)
	if !c.Holds(path) || !c.Holds(other) {
		t.Fatal("what it wrote, or a file that isn't there, came back as a change")
	}
	if err := os.WriteFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c.Holds(path) || c.Holds(other) {
		t.Fatal("a person's change, or a new file, was taken as held")
	}
}

func TestAFailedParseOfAnInterfaceIsKeptAsNothing(t *testing.T) {
	c, dir := New(), t.TempDir()
	failed := errors.New("no such file")
	for range 2 {
		if v, err := Parsed(c, dir, "x", func() (error, error) { return nil, failed }); v != nil || err != failed {
			t.Fatalf("a failed parse came back as %v, %v", v, err)
		}
	}
}
