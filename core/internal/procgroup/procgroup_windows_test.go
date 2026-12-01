package procgroup

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/process-automator/core/internal/winproc"
)

// treeEnv makes this test binary a process that starts one more of itself
// (printing its PID) and waits: a command with something it started.
const treeEnv = "PROCGROUP_TEST_TREE"

func TestMain(m *testing.M) {
	switch os.Getenv(treeEnv) {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^$")
		child.Env = append(os.Environ(), treeEnv+"=child")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		fmt.Println(child.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	case "child":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func running(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	r, _ := windows.WaitForSingleObject(h, 0)
	return r == uint32(windows.WAIT_TIMEOUT)
}

// startTree starts this test binary as a command (a group: New) that starts
// one more of itself; the command and its child's PID.
func startTree(t *testing.T) (*exec.Cmd, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), treeEnv+"=parent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	New(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatal(err)
	}
	if !running(child) {
		t.Fatalf("the child %d isn't running", child)
	}
	return cmd, child
}

// gone waits up to 5 seconds for process pid to end.
func gone(pid int) bool {
	for deadline := time.Now().Add(5 * time.Second); running(pid) && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	return !running(pid)
}

// Killing a command ends what it started too.
func TestSignalKillsTheTree(t *testing.T) {
	cmd, child := startTree(t)
	Signal(cmd, true)
	_ = cmd.Wait()
	if !gone(child) {
		t.Fatalf("the child %d outlived its command", child)
	}
}

// Killing a command already waited for doesn't go by its ID, which may be
// another process's by then; what it started still ends.
func TestSignalAfterWait(t *testing.T) {
	cmd, child := startTree(t)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !running(child) {
		t.Fatal("the child ended with its parent")
	}
	Signal(cmd, true)
	if !gone(child) {
		t.Fatalf("the child %d outlived its command", child)
	}
}

// A process whose parent ID is the command's but that started after the
// bound (until: the ID is another process's now) isn't taken for its child.
func TestEndDescendantsBound(t *testing.T) {
	before := time.Now().Add(-time.Second)
	cmd, child := startTree(t)
	defer func() {
		Signal(cmd, true)
		_ = cmd.Wait()
	}()
	winproc.EndDescendants(uint32(cmd.Process.Pid), time.Time{}, before)
	time.Sleep(500 * time.Millisecond)
	if !running(child) {
		t.Fatal("a process started after the bound was ended")
	}
}
