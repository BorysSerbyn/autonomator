package procgroup

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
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

// Killing a command ends what it started too, even once it has exited.
func TestSignalKillsTheTree(t *testing.T) {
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
	child, err := strconv.Atoi(line[:len(line)-1])
	if err != nil {
		child, _ = strconv.Atoi(line[:len(line)-2]) // \r\n
	}
	if !running(child) {
		t.Fatalf("the child %d isn't running", child)
	}
	Signal(cmd, true)
	_ = cmd.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for running(child) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if running(child) {
		t.Fatalf("the child %d outlived its command", child)
	}
}
