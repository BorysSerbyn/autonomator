package engine

import (
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func noDaemonFiles(a *App, _ secrets.Store) error {
	var errs []error
	for _, path := range []string{a.Layout.formerUnmet(), a.Layout.in("ssh-agent-problem"), a.Layout.in("update-auto.json")} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
