//go:build !unix && !windows

package procgroup

import (
	"os"
	"os/exec"
)

func Start(cmd *exec.Cmd) error { return cmd.Start() }

func Signal(cmd *exec.Cmd, _ bool) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func Interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}
