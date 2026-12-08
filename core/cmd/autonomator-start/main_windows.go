// autonomator-start runs a console program with no window: built as a Windows
// GUI program (-H windowsgui), it opens no console itself, and starts the
// command it's given with a console of its own that's never shown. The
// scheduler's Run value starts it at login (`autonomator-start <command>.exe
// login-items start`), so logging on shows no console window. It exits with
// the command's status.
package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	cmd := exec.Command(os.Args[1], os.Args[2:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		os.Exit(exit.ExitCode())
	case err != nil:
		os.Exit(1)
	}
}
