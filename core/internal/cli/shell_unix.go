//go:build unix

package cli

import (
	"io"
	"os/exec"
	"os/signal"
	"syscall"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func ignoreBrokenPipes() { signal.Ignore(syscall.SIGPIPE) }

func runShell(command string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	return cmd.Run()
}

func shellQuote(s string) string { return shQuote(s) }
