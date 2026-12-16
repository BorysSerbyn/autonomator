package engine

import (
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func permissionsInMemory(a *App, _ secrets.Store) error {
	var errs []error
	for _, p := range []string{a.Layout.in("permissions.json"), a.Layout.in("permission-requests")} {
		if err := os.RemoveAll(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
