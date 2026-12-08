//go:build !linux && !windows

// autonomator-tray is the Linux tray of an app built on autonomator
// (macOS has autonomator-ui).
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "autonomator-tray runs on Linux desktops (macOS has the menu bar app)")
	os.Exit(1)
}
