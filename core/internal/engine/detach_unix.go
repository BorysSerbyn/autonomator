//go:build unix && !linux

package engine

import (
	"os/exec"
	"syscall"
)

func startDetached(cmd *exec.Cmd, _ string) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
