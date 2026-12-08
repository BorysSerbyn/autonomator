package cli

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// endWithParent: Windows can't tie a child's life to its parent's when it
// starts; the watch ends at its next write once the tray is gone.
func endWithParent(*exec.Cmd) {}

// noWindow has the CLI, a console program, run with a console that's never
// shown: the tray, a GUI program, has none for it to share, so it would
// open a window of its own.
func noWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
