//go:build unix

package sysenv

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	startMarker = "__AUTONO_PATH__"
	endMarker   = "__AUTONO_END__"
)

func loginShellPath() (string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '%s%s%s' '`+startMarker+`' "$PATH" '`+endMarker+`'`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	s := string(out)
	start, end := strings.LastIndex(s, startMarker), strings.LastIndex(s, endMarker)
	if start < 0 || end < start {
		return "", errors.New("login shell printed no PATH")
	}
	return s[start+len(startMarker) : end], nil
}

func Writable(folder string) error { return unix.Access(folder, unix.W_OK|unix.X_OK) }
