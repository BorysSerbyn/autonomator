package browser

import "os/exec"

// Open opens a URL, file or folder with its default app (tests replace it).
var Open = func(target string) error { return exec.Command("open", target).Run() }

// Reveal shows a file selected in the Finder (tests replace it).
var Reveal = func(path string) error { return exec.Command("open", "-R", path).Run() }
