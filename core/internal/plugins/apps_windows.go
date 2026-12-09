package plugins

import (
	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

// appRunning reports whether a process's executable is named process
// (tests replace it).
var appRunning = winproc.Named

// openApp opens an app through the shell, minimised and without taking the
// focus (tests replace it).
var openApp = func(path string) error { return winproc.ShellOpen(path, windows.SW_SHOWMINNOACTIVE) }
