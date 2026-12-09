//go:build unix

package llm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type spawningCLI struct {
	fakeCLI
	script, pidFile string
}

func (c *spawningCLI) Command(ctx context.Context, _ CLIRun) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", c.script)
	cmd.Env = append(os.Environ(), "PIDFILE="+c.pidFile)
	return cmd, nil
}

func childPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && strings.HasSuffix(string(b), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the CLI never started its child")
	return 0
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("process %d the CLI started is still running", pid)
}

func runSpawning(t *testing.T, script string, cancel bool) (int, error) {
	t.Helper()
	orig := cliWaitDelay
	cliWaitDelay = 300 * time.Millisecond
	t.Cleanup(func() { cliWaitDelay = orig })
	cli := &spawningCLI{script: script, pidFile: filepath.Join(t.TempDir(), "child.pid")}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := (&CLI{Tool: cli}).Run(ctx, Job{Name: "t", Source: "Say hi."})
		done <- err
	}()
	pid := childPID(t, cli.pidFile)
	if cancel {
		stop()
	}
	select {
	case err := <-done:
		return pid, err
	case <-time.After(20 * time.Second):
		t.Fatal("the run didn't end")
		return pid, nil
	}
}

func TestAStoppedCLIRunEndsWhatItStarted(t *testing.T) {
	pid, err := runSpawning(t, `sleep 300 & echo $! > "$PIDFILE"; wait`, true)
	if err == nil {
		t.Error("a stopped CLI ran fine")
	}
	waitGone(t, pid)
}

func TestAStoppedCLIRunKillsWhatIgnoresTERM(t *testing.T) {
	pid, err := runSpawning(t, `trap '' TERM; sleep 300 & echo $! > "$PIDFILE"; wait`, true)
	if err == nil {
		t.Error("a killed CLI ran fine")
	}
	waitGone(t, pid)
}

func TestAFinishedCLIRunLeavesNothingBehind(t *testing.T) {
	pid, err := runSpawning(t, `sleep 300 >/dev/null 2>&1 & echo $! > "$PIDFILE"; echo done`, false)
	if err != nil {
		t.Fatal(err)
	}
	waitGone(t, pid)
}
