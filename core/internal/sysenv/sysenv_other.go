//go:build !unix && !windows

package sysenv

func loginShellPath() (string, error) { return "", nil }

func Writable(string) error { return nil }
