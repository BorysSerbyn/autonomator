package remote

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func controlOptions(string) []string { return nil }

func noWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// AgentProblem is why ssh can't use the SSH agent from this process ("" when it can).
func AgentProblem() string { return "" }
