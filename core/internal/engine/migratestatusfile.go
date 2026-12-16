package engine

import (
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func noStatusFile(a *App, _ secrets.Store) error {
	var errs []error
	for _, name := range []string{"run-status.json", "run-status.json.lock", "wake"} {
		if err := os.Remove(a.Layout.in(name)); !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
