//go:build !windows

package remote

import "os/exec"

func noWindow(*exec.Cmd) {}
