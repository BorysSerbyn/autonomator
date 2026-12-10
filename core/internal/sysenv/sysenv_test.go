package sysenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSavedLoginShellPath(t *testing.T) {
	sep := string(os.PathListSeparator)
	cache := filepath.Join(t.TempDir(), "login-path")
	t.Setenv("PATH", "/usr/bin"+sep+"/bin")
	if err := UseSavedLoginShellPath(cache, false); err != nil || os.Getenv("PATH") != "/usr/bin"+sep+"/bin" {
		t.Fatalf("no cache: %v %q", err, os.Getenv("PATH"))
	}
	if err := os.WriteFile(cache, []byte("/opt/tools"+sep+"/usr/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UseSavedLoginShellPath(cache, true); err != nil {
		t.Fatal(err)
	}
	if got, want := os.Getenv("PATH"), strings.Join([]string{"/usr/bin", "/bin", "/opt/tools"}, sep); got != want {
		t.Errorf("PATH %q, want %q", got, want)
	}
}

func TestNoSleepSinceJustNow(t *testing.T) {
	start := time.Now()
	if d := SleptSince(start); d < -time.Second || d > time.Second || Slept(start) {
		t.Fatalf("slept %s since just now", d)
	}
}
