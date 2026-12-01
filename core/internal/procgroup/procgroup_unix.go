//go:build unix

// Package procgroup ends a command together with whatever it started: the
// command runs in a process group of its own, which is signalled as a whole.
package procgroup

import (
	"os"
	"os/exec"
	"syscall"
)

// New starts cmd in a process group of its own, so it and whatever it starts
// end together. Call it before cmd starts.
func New(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// Signal asks cmd's process group to end (SIGTERM), or kills it (SIGKILL).
func Signal(cmd *exec.Cmd, kill bool) {
	if cmd.Process == nil {
		return
	}
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-cmd.Process.Pid, sig)
}

// Interruptible makes cancelling cmd (made with exec.CommandContext)
// interrupt it (SIGINT) rather than kill it, so it can record how it ended.
// Call it before cmd starts.
func Interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}
