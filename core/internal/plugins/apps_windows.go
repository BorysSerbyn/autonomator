package plugins

import (
	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/winproc"
)

var appRunning = winproc.Named

var openApp = func(path string) error { return winproc.ShellOpen(path, windows.SW_SHOWMINNOACTIVE) }
