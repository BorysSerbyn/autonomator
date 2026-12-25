package engine

import (
	"errors"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func originKeys(a *App, _ secrets.Store) error {
	paths, err := filepath.Glob(filepath.Join(a.Layout.History(), "*", "*.json"))
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, leftAsIs(editRecord(path, []string{`"trigger`}, func(v any) bool {
			origin := renamed(v, "trigger", "origin")
			return renamed(v, "triggerId", "occurrenceId") || origin
		})))
	}
	var everywhere func(v any) bool
	everywhere = func(v any) bool {
		changed := renamed(v, "trigger", "origin")
		for _, x := range items(v) {
			changed = everywhere(x) || changed
		}
		return changed
	}
	return errors.Join(append(errs, editJSON(a.Layout.formerRunStatus(), []string{`"trigger"`}, everywhere))...)
}

func installKinds(a *App, _ secrets.Store) error {
	return editJSON(a.formerInstalls().Path, []string{`"kind"`}, func(v any) bool {
		changed := false
		for _, rec := range items(field(v, "installs")) {
			if m, ok := rec.(map[string]any); ok && m["kind"] != nil {
				delete(m, "kind")
				changed = true
			}
		}
		return changed
	})
}
