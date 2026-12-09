package tray

import (
	"os/exec"
	"syscall"

	win "golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/pwsh"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: win.CREATE_NEW_PROCESS_GROUP | win.DETACHED_PROCESS}
}

func noDisplay(func(string) string) string { return "" }

func terminal(command []string) (*exec.Cmd, error) {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: `cmd.exe /d /c start "" powershell.exe -NoExit -NoProfile -EncodedCommand ` +
			pwsh.Encode(pwsh.Call(command)),
		CreationFlags: win.CREATE_NO_WINDOW | win.CREATE_NEW_PROCESS_GROUP,
	}
	return cmd, nil
}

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
