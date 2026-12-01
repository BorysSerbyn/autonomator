package tray

import (
	"os/exec"
	"strings"
	"syscall"

	win "golang.org/x/sys/windows"
)

// detach starts cmd so it outlives the tray: a process group of its own,
// and no console (the windows app is a GUI program).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: win.CREATE_NEW_PROCESS_GROUP | win.DETACHED_PROCESS}
}

// noDisplay: a Windows desktop always has one.
func noDisplay(func(string) string) string { return "" }

// terminal is command (its arguments one by one) run in a console window of
// its own, through cmd /k so it stays open: Windows' default terminal shows
// it (Windows Terminal on Windows 11).
func terminal(command []string) (*exec.Cmd, error) {
	var line strings.Builder
	for i, a := range command {
		if i > 0 {
			line.WriteByte(' ')
		}
		line.WriteString(syscall.EscapeArg(a))
	}
	cmd := exec.Command("cmd.exe")
	// Through `start`: a process Go starts gets the tray's standard handles
	// (NUL, a GUI program has none), so a cmd started straight away would read
	// NUL and end at once; start gives the new console its own. cmd reads its
	// own command line: the command goes to it as written.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /d /c start "" cmd.exe /k "` + line.String() + `"`,
		CreationFlags: win.CREATE_NO_WINDOW | win.CREATE_NEW_PROCESS_GROUP,
	}
	return cmd, nil
}

// openURL opens a link with its default app (ShellExecute "open").
func openURL(url string) error {
	verb, err := win.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := win.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return win.ShellExecute(0, verb, target, nil, nil, win.SW_SHOWNORMAL)
}
