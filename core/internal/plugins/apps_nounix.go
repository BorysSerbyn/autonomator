//go:build !unix && !windows

package plugins

var appRunning = func(string) bool { return true }
