package instance

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "inst")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func TestAHolderThatDiedLetsGo(t *testing.T) {
	if os.Getenv("INSTANCE_CHILD") != "" {
		if _, err := Replace(os.Getenv("INSTANCE_DIR"), "w", time.Second); err != nil {
			os.Exit(3)
		}
		_, _ = os.Stdout.WriteString("held\n")
		time.Sleep(time.Minute)
		return
	}
	dir := shortDir(t)
	cmd := exec.Command(os.Args[0], "-test.run", "^TestAHolderThatDiedLetsGo$")
	cmd.Env = append(os.Environ(), "INSTANCE_CHILD=1", "INSTANCE_DIR="+dir)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := out.Read(buf); err != nil || string(buf) != "held\n" {
		t.Fatalf("child: %q %v", buf, err)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(dir, "w.sock")); err != nil {
		t.Fatalf("no socket left behind: %v", err)
	}
	h, err := Replace(dir, "w", time.Second)
	if err != nil {
		t.Fatalf("claim after the holder died: %v", err)
	}
	h.Release()
}

func TestReplaceAsksTheHolderToQuit(t *testing.T) {
	dir := shortDir(t)
	h, err := Replace(dir, "window", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for ask := range h.Raised {
			if ask == QuitAsk {
				h.Release()
				return
			}
		}
	}()
	h2, err := Replace(dir, "window", 2*time.Second)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	defer h2.Release()
	if pid := holderPID(dir, "window"); pid != os.Getpid() {
		t.Fatalf("the lock names %d", pid)
	}
}

func TestReplaceEndsAHolderThatDoesntQuit(t *testing.T) {
	dir := shortDir(t)
	h, err := Replace(dir, "window", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "window.lock"), []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := Terminate
	t.Cleanup(func() { Terminate = old })
	var ended int
	Terminate = func(pid int) error { ended = pid; h.Release(); return nil }
	h2, err := Replace(dir, "window", 200*time.Millisecond)
	if err != nil || ended != 4242 {
		t.Fatalf("replace: %v, ended %d", err, ended)
	}
	h2.Release()
}
