package loginitems

import (
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// daemonEnv makes this test binary, started as `<it> daemon` (as the real
// scheduler's spawn starts the CLI), a stand-in daemon: it holds the stop
// event as the real one does (cli's daemonContext) and writes its PID;
// "stops" ends when the event is set, "stubborn" never does (and starts a
// child, a run, for ending it to end too). childEnv is that child.
const (
	daemonEnv = "LOGINITEMS_TEST_DAEMON"
	childEnv  = "LOGINITEMS_TEST_CHILD"
)

func init() { asDaemon = standInDaemon }

func standInDaemon() {
	if os.Getenv(childEnv) == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	mode := os.Getenv(daemonEnv)
	if mode == "" || len(os.Args) < 2 || os.Args[1] != "daemon" {
		return
	}
	data, err := schedulerData()
	if err != nil {
		os.Exit(2)
	}
	name, _ := windows.UTF16PtrFromString(StopEventName(daemonLock(data)))
	ev, err := windows.CreateEvent(nil, 1, 0, name)
	if ev == 0 || err != nil {
		os.Exit(3) // ERROR_ALREADY_EXISTS too: a second daemon
	}
	pidFile := SchedulerPIDFile(data)
	_ = WritePID(pidFile)
	if mode == "stubborn" {
		child := exec.Command(os.Args[0], "-test.run=^$")
		child.Env = append(os.Environ(), childEnv+"=1")
		if child.Start() == nil {
			_ = os.WriteFile(pidFile+".child", []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	_, _ = windows.WaitForSingleObject(ev, windows.INFINITE)
	RemovePID(pidFile)
	_ = windows.CloseHandle(ev)
	os.Exit(0)
}

func processRunning(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	r, _ := windows.WaitForSingleObject(h, 0)
	return r == uint32(windows.WAIT_TIMEOUT)
}

// With the real processes and stop event (the daemon a stand-in): starting
// twice starts one, stopping twice stops it, and it starts again after.
func TestSchedulerStartStopOnWindows(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv(daemonEnv, "stops")
	labels := Labels()
	for round := range 2 {
		for range 2 {
			if _, err := Start(labels); err != nil {
				t.Fatalf("round %d: start: %v", round, err)
			}
			if up, _ := isSchedulerRunning(""); !up {
				t.Fatalf("round %d: not running after start", round)
			}
		}
		for range 2 {
			if out, err := Stop(labels, t.TempDir(), nil); err != nil {
				t.Fatalf("round %d: stop: %v (%+v)", round, err, out)
			}
			if up, _ := isSchedulerRunning(""); up {
				t.Fatalf("round %d: running after stop", round)
			}
		}
	}
}

// A daemon that doesn't stop when asked is ended, with what it started.
func TestSchedulerEndedOnWindows(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv(daemonEnv, "stubborn")
	old := schedulerWait
	schedulerWait = 2 * time.Second
	t.Cleanup(func() { schedulerWait = old })
	if _, err := Start(Labels()); err != nil {
		t.Fatal(err)
	}
	data, _ := schedulerData()
	var child int
	for deadline := time.Now().Add(5 * time.Second); child == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(SchedulerPIDFile(data) + ".child")
		child, _ = strconv.Atoi(string(b))
	}
	if child == 0 || !processRunning(child) {
		t.Fatal("the stand-in daemon's run didn't start")
	}
	if err := stopScheduler(""); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if up, _ := isSchedulerRunning(""); !up && !processRunning(child) {
			return
		}
	}
	t.Fatal("the daemon, or its run, outlived being ended")
}
