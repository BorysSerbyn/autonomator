// Package procgroup ends a command together with whatever it started: the
// command runs in a process group of its own, which is signalled as a whole.
package procgroup

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows a process group is a console's: asking one to end is
// CTRL_BREAK_EVENT to it, which reaches the console programs in it that
// share this process's console (the scheduler's, never shown; a terminal's).
// Killing ends the command and every process descended from it, found by
// their parent IDs: a Job object would be surer, but os/exec can't start a
// process inside one, and putting it in one after it starts misses what it
// starts first.

// started is when each command was made a group (New), so a process whose
// parent ID is the command's but that started before it (the ID reused)
// isn't taken for its child.
var started sync.Map // *exec.Cmd → time.Time

// New starts cmd in a process group of its own, so it and whatever it starts
// end together. Call it before cmd starts.
func New(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	started.Store(cmd, time.Now().Add(-time.Second))
}

// Signal asks cmd's process group to end (Ctrl+Break), or kills cmd and
// every process descended from it. One that can't be asked (it shares no
// console with this process) is killed.
func Signal(cmd *exec.Cmd, kill bool) {
	if cmd.Process == nil {
		return
	}
	if !kill && breakGroup(cmd.Process.Pid) == nil {
		return
	}
	since, _ := started.Load(cmd)
	if kill {
		started.Delete(cmd)
	}
	t, _ := since.(time.Time)
	killTree(uint32(cmd.Process.Pid), t)
}

// Interruptible makes cancelling cmd (made with exec.CommandContext)
// interrupt it, as Ctrl+Break does, rather than kill it, so it can record
// how it ended; one that can't be interrupted is killed. Call it before cmd
// starts.
func Interruptible(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	cmd.Cancel = func() error {
		if breakGroup(cmd.Process.Pid) != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}

var procGenerateConsoleCtrlEvent = windows.NewLazySystemDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")

// breakGroup sends CTRL_BREAK_EVENT to the process group led by pid.
func breakGroup(pid int) error {
	if r, _, err := procGenerateConsoleCtrlEvent.Call(windows.CTRL_BREAK_EVENT, uintptr(pid)); r == 0 {
		return err
	}
	return nil
}

// killTree terminates root and its descendants started since then.
func killTree(root uint32, since time.Time) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		terminate(root, time.Time{})
		return
	}
	children := map[uint32][]uint32{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID != e.ParentProcessID {
			children[e.ParentProcessID] = append(children[e.ParentProcessID], e.ProcessID)
		}
	}
	_ = windows.CloseHandle(snap)
	terminate(root, time.Time{})
	seen := map[uint32]bool{root: true}
	for queue := children[root]; len(queue) > 0; queue = queue[1:] {
		pid := queue[0]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		if terminate(pid, since) {
			queue = append(queue, children[pid]...)
		}
	}
}

// terminate ends process pid if it started after since (zero: whenever);
// whether it was one to end.
func terminate(pid uint32, since time.Time) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER) // gone: its children may not be
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if !since.IsZero() {
		var created, exited, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil &&
			time.Unix(0, created.Nanoseconds()).Before(since) {
			return false // another process, with a reused ID
		}
	}
	_ = windows.TerminateProcess(h, 1)
	return true
}
