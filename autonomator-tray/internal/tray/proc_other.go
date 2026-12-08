//go:build !unix && !windows

package tray

import (
	"errors"
	"os/exec"
)

// detach: nothing to do where the tray doesn't run.
func detach(*exec.Cmd) {}

// noDisplay: there's none where the tray doesn't run.
func noDisplay(func(string) string) string { return "no display on this OS" }

// terminal: there's none where the tray doesn't run.
func terminal([]string) (*exec.Cmd, error) { return nil, ErrNoTerminal }

// openURL: nothing opens links where the tray doesn't run.
func openURL(string) error { return errors.New("can't open links on this OS") }
