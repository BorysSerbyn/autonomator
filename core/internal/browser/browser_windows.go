package browser

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

// Open opens a URL, file or folder with its default app, as a
// double-click would (tests replace it).
var Open = func(target string) error { return winproc.ShellOpen(target, windows.SW_SHOWNORMAL) }

// Reveal shows a file selected in its folder in File Explorer (tests
// replace it). Explorer exits non-zero even when it worked: it isn't checked.
var Reveal = func(path string) error {
	cmd := exec.Command("explorer.exe")
	// explorer parses its own command line: /select,"<path>" as one argument.
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
