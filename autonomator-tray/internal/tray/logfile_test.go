package tray

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheLogStaysSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "frontend.log")
	l, err := OpenLog(path, 64)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{strings.Repeat("a", 40) + "\n", strings.Repeat("b", 40) + "\n"} {
		if _, err := l.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	now, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".old")
	if !strings.HasPrefix(string(now), "b") || !strings.HasPrefix(string(old), "a") {
		t.Fatalf("now %q, old %q", now, old)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("c"), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenLog(path, 64); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Size() != 0 {
		t.Fatalf("not started again: %d bytes", st.Size())
	}
}

func TestTheLogHasTheWindowsAppsErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frontend.log")
	l, err := OpenLog(path, LogLimit)
	if err != nil {
		t.Fatal(err)
	}
	out := log.Writer()
	SetLog(l)
	t.Cleanup(func() {
		logMu.Lock()
		logFile = nil
		logMu.Unlock()
		log.SetOutput(out)
	})
	cliPath := windowsApp(t, "echo 'no OpenGL here' >&2; exit 1\n")
	failed := make(chan error, 1)
	if err := openWindow(display, cliPath, Window{Kind: SettingsWindow}, func(err error) { failed <- err }); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-failed:
		if !strings.Contains(err.Error(), "what it said is in the log") {
			t.Errorf("the alert: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no failure said")
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "no OpenGL here\n") ||
		!strings.Contains(string(b), "the settings window didn't open (exit status 1: what it said is in the log)") {
		t.Fatalf("%s", b)
	}
}
