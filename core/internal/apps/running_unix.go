//go:build unix

package apps

import "os/exec"

func Running(process string) bool { return exec.Command("pgrep", "-x", process).Run() == nil }
