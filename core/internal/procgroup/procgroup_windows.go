// Package procgroup ends a command together with whatever it started: the
// command runs in a process group of its own, which is signalled as a whole.
package procgroup

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/process-automator/core/internal/winproc"
)

// On Windows a process group is a console's: asking one to end is
// CTRL_BREAK_EVENT to it, which reaches the console programs in it that
// share this process's console (the scheduler's, never shown; a terminal's).
// Killing ends the command (by its handle) and every process descended from
// it, found by their parent IDs (winproc.EndDescendants): a Job object would
// be surer, but os/exec can't start a process inside one, and putting it in
// one after it starts misses what it starts first.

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
	killTree(cmd, t)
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

// killTree ends cmd and every process descended from it that started since
// then. cmd itself is ended through its own handle (os.Process), never by
// its ID: once it's been waited for, that ID may be another process's, whose
// children (started since it did) aren't cmd's either.
func killTree(cmd *exec.Cmd, since time.Time) {
	root := uint32(cmd.Process.Pid)
	var until time.Time
	if errors.Is(cmd.Process.Kill(), os.ErrProcessDone) {
		if t, ok := winproc.Created(root); ok {
			until = t // the ID is another process's now
		}
	}
	winproc.EndDescendants(root, since, until)
}
