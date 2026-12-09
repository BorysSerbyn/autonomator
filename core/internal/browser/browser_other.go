//go:build !darwin && !linux && !windows

package browser

import (
	"errors"
	"runtime"
)

// Open isn't implemented on this OS; callers print the URL instead.
var Open = func(string) error { return errors.New("can't open files or URLs on " + runtime.GOOS) }

// Reveal isn't implemented on this OS; callers print the path instead.
var Reveal = func(string) error { return errors.New("can't show files on " + runtime.GOOS) }
