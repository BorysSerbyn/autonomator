//go:build unix

package tray

import (
	"os"
	"os/exec"
	"syscall"
)

// detach starts cmd in a session of its own, so it outlives the tray (a
// terminal it opened stays when the tray quits or restarts).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// noDisplay says why there's no display to show a window on ("": there is).
func noDisplay(getenv func(string) string) string {
	if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
		return "no display (DISPLAY, WAYLAND_DISPLAY)"
	}
	return ""
}

// terminal is command (its arguments one by one) run in my terminal,
// detached, ready to start.
func terminal(command []string) (*exec.Cmd, error) {
	argv, err := TerminalCommand(os.Getenv, exec.LookPath, command)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	detach(cmd)
	return cmd, nil
}

// openURL opens a link with xdg-open, not waiting for it.
func openURL(url string) error {
	cmd := exec.Command("xdg-open", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
