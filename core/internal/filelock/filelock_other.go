//go:build !unix && !windows

package filelock

import (
	"errors"
	"os"
	"runtime"
)

var errUnsupported = errors.New("file locks aren't implemented on " + runtime.GOOS)

func lock(*os.File, bool) error { return errUnsupported }

func lockShared(*os.File) error { return errUnsupported }

func unlock(*os.File) error { return nil }
