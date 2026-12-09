//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "autonomator-start is for Windows only")
	os.Exit(2)
}
