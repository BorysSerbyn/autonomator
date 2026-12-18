package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func locksInMemory(a *App, _ secrets.Store) error {
	paths := []string{a.Layout.in("run.lock"), a.Layout.in("stop"), a.Layout.in("start.log")}
	for _, pattern := range []string{"routine-*.lock", "catch-up-*.lock", "catch-up-*.stop"} {
		found, _ := filepath.Glob(filepath.Join(a.Layout.Locks(), pattern))
		paths = append(paths, found...)
	}
	appLocks := filepath.Join(a.Layout.Locks(), "apps")
	held, _ := os.ReadDir(appLocks)
	for _, e := range held {
		for _, name := range []string{"guard.lock", "in-use.lock", "holders"} {
			paths = append(paths, filepath.Join(appLocks, e.Name(), name))
		}
	}
	var errs []error
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
