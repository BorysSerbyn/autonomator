//go:build !linux && !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "autonomator-tray runs on Linux desktops (macOS has the menu bar app)")
	os.Exit(1)
}
