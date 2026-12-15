package engine

import (
	"errors"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func writesAsCalls(a *App, _ secrets.Store) error {
	paths, err := filepath.Glob(filepath.Join(a.Layout.History(), "*", "*.json"))
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, leftAsIs(editRecord(path, []string{`"writes"`}, func(v any) bool {
			res, _ := field(v, "result").(map[string]any)
			writes := items(res["writes"])
			if len(writes) == 0 || len(items(res["calls"])) > 0 {
				return false
			}
			dryRun, _ := res["dryRun"].(bool)
			calls := make([]any, 0, len(writes))
			for _, w := range writes {
				m, ok := w.(map[string]any)
				if !ok {
					continue
				}
				call := map[string]any{"tool": m["tool"], "args": m["args"], "write": true}
				for _, key := range []string{"server", "error"} {
					if s, _ := m[key].(string); s != "" {
						call[key] = s
					}
				}
				if dryRun {
					call["intercepted"] = true
				}
				calls = append(calls, call)
			}
			res["calls"] = calls
			return true
		})))
	}
	return errors.Join(errs...)
}
