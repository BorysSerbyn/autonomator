package llm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestAKnownVersionIsAskedForAgainOnlyOnceTheCLIIsAnother(t *testing.T) {
	calls, version := 0, "2.1.331 (Claude Code)"
	t.Cleanup(SetVersionForTests(func(string) (string, error) {
		calls++
		if version == "" {
			return "", errors.New("exit status 1")
		}
		return version, nil
	}))
	path, ctx := filepath.Join(t.TempDir(), "claude"), context.Background()
	if _, err := installedAt(ctx, path, nil); err == nil {
		t.Error("a missing binary has a version")
	}
	is := func(body string) {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	is("one")
	known, err := installedAt(ctx, path, nil)
	if err != nil || known.Version.String() != "2.1.331" {
		t.Fatalf("%+v, %v", known, err)
	}
	if again, err := installedAt(ctx, path, known); err != nil || again != known || calls != 1 {
		t.Fatalf("ran claude --version %d times: %+v, %v", calls, again, err)
	}
	version = "2.2.0"
	is("updated")
	if known, err = installedAt(ctx, path, known); err != nil || known.Version.String() != "2.2.0" || calls != 2 {
		t.Fatalf("after an update: %+v (%d runs), %v", known, calls, err)
	}
	version = ""
	is("broken by an update")
	known, err = installedAt(ctx, path, known)
	if _, still := installedAt(ctx, path, known); err == nil || still == nil || still.Error() != err.Error() || calls != 3 {
		t.Fatalf("one that doesn't say: %v, then %v (%d runs)", err, still, calls)
	}
}

type anyVersion struct{}

func (anyVersion) Since() Version { return MustVersion("1.0") }

func TestACLIIsAskedOnceForItsVersionAndKnownToBeMissing(t *testing.T) {
	calls := 0
	t.Cleanup(SetVersionForTests(func(string) (string, error) { calls++; return "2.0", nil }))
	path := filepath.Join(t.TempDir(), "claude")
	look := func() (string, error) { return path, nil }
	if err := os.WriteFile(path, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	var e Env
	for range 2 {
		if is, _, err := FindCLI(&e, look, Protocols[anyVersion]{Impls: []anyVersion{{}}}); err != nil || is != e.KnownCLI || e.KnownCLI.Missing() || calls != 1 {
			t.Fatalf("found %+v, known %+v, %v, asked %d times", is, e.KnownCLI, err, calls)
		}
	}
	now := e.KnownCLI.ReadAt
	if !e.KnownCLI.StillStands(now.Add(time.Minute)) || e.KnownCLI.StillStands(now.Add(cliVersionStands)) || (&InstalledCLI{Path: path, Unread: "exit status 1", ReadAt: now}).StillStands(now) {
		t.Fatal("a version stands for an hour, one that couldn't be read not at all")
	}
	look = func() (string, error) { return "", errors.New("not on PATH") }
	if is, _, err := FindCLI(&e, look, Protocols[anyVersion]{}); err == nil || is != nil || !e.KnownCLI.Missing() || (*InstalledCLI)(nil).Missing() {
		t.Fatalf("missing: %+v, known %+v, %v", is, e.KnownCLI, err)
	}
}
