//go:build !unix && !windows

package procgroup

import (
	"os"
	"os/exec"
)

type Group struct{ cmd *exec.Cmd }

func (g *Group) Start() error { return g.cmd.Start() }

func (g *Group) Signal(bool) {
	if g.cmd.Process != nil {
		_ = g.cmd.Process.Kill()
	}
}

func Interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}
