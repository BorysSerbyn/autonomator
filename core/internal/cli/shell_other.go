//go:build !unix && !windows

package cli

import (
	"errors"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

// detach does nothing special on this OS.
func detach(*exec.Cmd) {}

// runShell isn't implemented on this OS.
func runShell(string, io.Reader, io.Writer, io.Writer) error {
	return errors.New("shell commands aren't supported on " + runtime.GOOS)
}

// shellQuote quotes a word for sh.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
