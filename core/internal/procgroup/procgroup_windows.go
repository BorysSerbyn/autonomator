package procgroup

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

var started sync.Map

func Start(cmd *exec.Cmd) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	started.Store(cmd, time.Now().Add(-time.Second))
	if err := cmd.Start(); err != nil {
		return err
	}
	endWithThisProcess(cmd.Process.Pid)
	return nil
}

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
