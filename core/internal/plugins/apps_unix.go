//go:build unix

package plugins

import "os/exec"

var appRunning = func(process string) bool { return exec.Command("pgrep", "-x", process).Run() == nil }
