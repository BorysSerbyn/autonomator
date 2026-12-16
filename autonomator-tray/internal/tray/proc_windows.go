package tray

import (
	"os/exec"
	"syscall"

	win "golang.org/x/sys/windows"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: win.CREATE_NEW_PROCESS_GROUP | win.DETACHED_PROCESS}
}

func noDisplay(func(string) string) string { return "" }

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
