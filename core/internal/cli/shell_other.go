//go:build !unix && !windows

package cli

import (
	"errors"
	"io"
	"runtime"
)

func runShell(string, io.Reader, io.Writer, io.Writer, ...string) error {
	return errors.New("shell commands aren't supported on " + runtime.GOOS)
}

func shellQuote(s string) string { return shQuote(s) }

func ignoreBrokenPipes() {}
