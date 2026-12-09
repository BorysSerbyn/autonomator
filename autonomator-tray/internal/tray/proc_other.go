//go:build !unix && !windows

package tray

import (
	"errors"
	"os/exec"
)

func detach(*exec.Cmd) {}

func noDisplay(func(string) string) string { return "no display on this OS" }

func terminal([]string) (*exec.Cmd, error) { return nil, ErrNoTerminal }

func openURL(string) error { return errors.New("can't open links on this OS") }
