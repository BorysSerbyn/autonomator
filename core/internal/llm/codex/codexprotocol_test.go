package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

func TestCodexAt(t *testing.T) {
	version := "codex-cli 0.171.0"
	t.Cleanup(llm.SetVersionForTests(func(string) (string, error) { return version, nil }))
	dir := t.TempDir()
	path, cache := filepath.Join(dir, "codex"), filepath.Join(dir, "cli-versions.json")
	_ = os.WriteFile(path, []byte("x"), 0o700)
	if p, err := Protocols.At(context.Background(), path, cache); err != nil || p != Protocols.Newest() {
		t.Fatalf("%v %v", p, err)
	}
	version = "codex-cli 0.1.0"
	_ = os.WriteFile(path, []byte("older"), 0o700)
	var old *llm.TooOldError
	if _, err := Protocols.At(context.Background(), path, cache); !errors.As(err, &old) {
		t.Fatalf("too old: %v", err)
	}
}

func TestCodexLoginProblem(t *testing.T) {
	p := Protocols.Newest()
	if args := strings.Join(p.LoginStatusArgs(), " "); !strings.HasSuffix(args, "login status") {
		t.Errorf("args %q", args)
	}
	for _, c := range []struct {
		out  string
		ok   bool
		want string
	}{{"Logged in using ChatGPT\n", true, ""}, {"Not logged in\n", false, "Not logged in"}, {"", false, "not signed in"}} {
		if got := p.LoginProblem(c.out, c.ok); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.out, c.ok, got, c.want)
		}
	}
}
