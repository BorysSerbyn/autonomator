//go:build !unix

// Package procgroup ends a command together with whatever it started: the
// command runs in a process group of its own, which is signalled as a whole.
package procgroup

import "os/exec"

// New: without process groups, only the command itself is ended.
func New(*exec.Cmd) {}

// Signal kills the command (there's no asking it first).
func Signal(cmd *exec.Cmd, _ bool) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
