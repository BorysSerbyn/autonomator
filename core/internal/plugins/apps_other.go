//go:build !darwin && !linux && !windows

package plugins

import (
	"errors"
	"runtime"
)

// openApp isn't implemented here.
var openApp = func(string) error { return errors.New("can't open apps on " + runtime.GOOS) }
