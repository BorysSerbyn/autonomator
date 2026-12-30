//go:build unix

package procgroup

import (
	"os"
	"os/exec"
	"syscall"
)

type Group struct{ cmd *exec.Cmd }

func (g *Group) Start() error {
	cmd := g.cmd
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	if err := cmd.Start(); err != nil {
		return err
	}
	ends.tell("+", cmd.Process.Pid)
	return nil
}

func (g *Group) Signal(kill bool) {
	if g.cmd.Process == nil {
		return
	}
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-g.cmd.Process.Pid, sig)
	if kill {
		ends.tell("-", g.cmd.Process.Pid)
	}
}

func Interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}
