//go:build unix

package plugins

import "os/exec"

// appRunning reports whether a process is named process.
var appRunning = func(process string) bool { return exec.Command("pgrep", "-x", process).Run() == nil }
