//go:build unix

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestServedRunOutlivesItsSession(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	pidFile := filepath.Join(t.TempDir(), "run.pid")
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n",
		"echo $PPID > '"+pidFile+"'\nsleep 1\necho 'Copied' > \"$PA_RESULT\"\n", true)
	enginetest.AddProgram(t, a, "untrusted", "executable: ./prog\nwrites: false\n", "true\n", false)
	c := startServe(t, a.Layout.Config(), false, func(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} })
	if res := c.ask(t, "start", map[string]any{"routine": "untrusted"}); res.ExitCode == 0 || !strings.Contains(res.Error, "isn't trusted") {
		t.Fatalf("started an untrusted program: %+v", res)
	}
	if res := c.ask(t, "start", map[string]any{"routine": "backup"}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	if err := syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	enginetest.WaitOutcome(t, a, "backup", runstatus.OutcomeSuccess)
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run didn't end")
		}
	}
}
