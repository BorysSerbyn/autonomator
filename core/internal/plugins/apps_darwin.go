package plugins

import "os/exec"

var openApp = func(path string) error { return exec.Command("open", "-g", path).Run() }
