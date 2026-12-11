//go:build !unix && !windows

package apps

func Running(string) bool { return true }
