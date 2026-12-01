package tray

import (
	"os/exec"
	"syscall"

	win "golang.org/x/sys/windows"

	"github.com/BorysSerbyn/process-automator/automator-tray/internal/pwsh"
)

// detach starts cmd so it outlives the tray: a process group of its own,
// and no console (the windows app is a GUI program).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: win.CREATE_NEW_PROCESS_GROUP | win.DETACHED_PROCESS}
}

// noDisplay: a Windows desktop always has one.
func noDisplay(func(string) string) string { return "" }

// terminal is command (its arguments one by one) run in a console window of
// its own, through PowerShell with -NoExit so it stays open: Windows' default
// terminal shows it (Windows Terminal on Windows 11).
func terminal(command []string) (*exec.Cmd, error) {
	cmd := exec.Command("cmd.exe")
	// Through cmd's `start`: a process Go starts gets the tray's standard
	// handles (NUL, a GUI program has none), so a console program started
	// straight away would read NUL and end at once; start gives the new
	// console its own. cmd reads its own command line, and two cmds parse
	// this one (& | ( ) ^ in a path, a profile's, would be theirs), so the
	// command goes in encoded (pwsh.Encode), with nothing for them to read.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd.exe /d /c start "" powershell.exe -NoExit -NoProfile -EncodedCommand ` +
			pwsh.Encode(pwsh.Call(command)),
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
