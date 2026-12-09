//go:build !unix && !windows

package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func tryLock(*os.File) (bool, error) { return true, nil }

func terminate(int) error { return errors.New("not supported on this OS") }

func userDir(app string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", app, os.Getuid()))
}
