package engine

import (
	"errors"
	"io/fs"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func noUnmetFile(a *App, _ secrets.Store) error {
	if err := os.Remove(a.Layout.Unmet()); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
