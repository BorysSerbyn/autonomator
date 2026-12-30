package procgroup

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

type Group struct {
	cmd   *exec.Cmd
	since time.Time
}

func (g *Group) Start() error {
	cmd := g.cmd
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	g.since = time.Now().Add(-time.Second)
	if err := cmd.Start(); err != nil {
		return err
	}
	endWithThisProcess(cmd.Process.Pid)
	return nil
}

func (g *Group) Signal(kill bool) {
	if g.cmd.Process == nil || !kill && breakGroup(g.cmd.Process.Pid) == nil {
		return
	}
	killTree(g.cmd, g.since)
}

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

func breakGroup(pid int) error {
	if r, _, err := procGenerateConsoleCtrlEvent.Call(windows.CTRL_BREAK_EVENT, uintptr(pid)); r == 0 {
		return err
	}
	return nil
}

func killTree(cmd *exec.Cmd, since time.Time) {
	root := uint32(cmd.Process.Pid)
	var until time.Time
	if errors.Is(cmd.Process.Kill(), os.ErrProcessDone) {
		if t, ok := winproc.Created(root); ok {
			until = t
		}
	}
	winproc.EndDescendants(root, since, until)
}
