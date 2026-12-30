package engine

import (
	"errors"
	"os"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

var formerCopies = []string{"cli-versions.json", "cli-versions.json.lock", "plan-usage.json", "plan-usage.json.lock", "release-notes"}

func nothingKeptBesideTheGraph(a *App, _ secrets.Store) error {
	var errs []error
	for _, name := range formerCopies {
		errs = append(errs, leftAsIs(os.RemoveAll(a.Layout.in(name))))
	}
	return errors.Join(errs...)
}
