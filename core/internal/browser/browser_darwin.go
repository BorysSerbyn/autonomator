package browser

import "os/exec"

var Open = func(target string) error { return exec.Command("open", target).Run() }

var Reveal = func(path string) error { return exec.Command("open", "-R", path).Run() }
