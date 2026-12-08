//go:build !windows

// autonomator-start is Windows-only: it runs a console program with no window
// (see main_windows.go). Elsewhere it says so.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "autonomator-start is for Windows only")
	os.Exit(2)
}
