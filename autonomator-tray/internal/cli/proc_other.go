//go:build !linux && !windows

package cli

import "os/exec"

func endWithParent(*exec.Cmd) {}

func noWindow(*exec.Cmd) {}
