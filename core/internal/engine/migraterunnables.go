package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func oneRunList(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.formerRunStatus(), []string{`"hooks"`}, func(v any) bool {
		m, ok := v.(map[string]any)
		hooks, has := m["hooks"].([]any)
		if !ok || !has {
			return false
		}
		routines, _ := m["routines"].([]any)
		m["routines"] = append(routines, hooks...)
		delete(m, "hooks")
		return true
	})
}
