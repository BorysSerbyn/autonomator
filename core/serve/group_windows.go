package serve

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | createNoWindow}
}

func killGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
