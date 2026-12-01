//go:build !unix && !windows

package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// tryLock: windows run on Linux, Windows (and macOS for development);
// elsewhere every process holds its own window.
func tryLock(*os.File) (bool, error) { return true, nil }

// terminate: there's no other holder to end here.
func terminate(int) error { return errors.New("not supported on this OS") }

// userDir is my own folder in the temp folder.
func userDir(app string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", app, os.Getuid()))
}
