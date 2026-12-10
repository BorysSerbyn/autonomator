package llm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVersions(t *testing.T) {
	if v, err := ParseVersion("2.1.331 (Claude Code)\n"); err != nil || v.String() != "2.1.331" {
		t.Fatalf("parsed %v, %v", v, err)
	}
	if v, err := ParseVersion("codex-cli 0.171.0\n"); err != nil || v.String() != "0.171.0" {
		t.Fatalf("parsed %v, %v", v, err)
	}
	if _, err := ParseVersion("Claude Code"); err == nil {
		t.Fatal("no version parsed as one")
	}
	if !MustVersion("2.1.9").Less(MustVersion("2.1.10")) || MustVersion("3.0.0").Less(MustVersion("2.9.9")) {
		t.Fatal("versions compare as strings")
	}
}

func TestInstalledVersionCached(t *testing.T) {
	calls, version := 0, "2.1.331 (Claude Code)"
	fake := func(name string) (string, error) {
		calls++
		if name != "claude" {
			return "", errors.New("unknown")
		}
		return version, nil
	}
	t.Cleanup(SetVersionForTests(fake))
	dir := t.TempDir()
	path, cache := filepath.Join(dir, "claude"), filepath.Join(dir, "cli-versions.json")
	if err := os.WriteFile(path, []byte("one"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for range 2 {
		if v, err := InstalledVersion(ctx, path, cache); err != nil || v.String() != "2.1.331" {
			t.Fatalf("%v, %v", v, err)
		}
	}
	SetVersionForTests(fake)
	if v, _ := InstalledVersion(ctx, path, cache); v.String() != "2.1.331" || calls != 1 {
		t.Fatalf("ran claude --version %d times", calls)
	}
	version = "2.2.0"
	if err := os.WriteFile(path, []byte("updated"), 0o700); err != nil {
		t.Fatal(err)
	}
	if v, _ := InstalledVersion(ctx, path, cache); v.String() != "2.2.0" || calls != 2 {
		t.Fatalf("after an update: %v (%d runs)", v, calls)
	}
	if _, err := InstalledVersion(ctx, filepath.Join(dir, "gone"), cache); err == nil {
		t.Error("a missing binary has a version")
	}
}
