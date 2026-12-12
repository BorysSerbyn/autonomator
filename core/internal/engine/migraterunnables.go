package engine

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func oneRunList(a *App, _ secrets.Store) error {
	err := editJSON(a.Layout.RunStatus(), []string{`"hooks"`}, func(v any) bool {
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
	if err != nil {
		return err
	}
	return editJSON(a.Layout.Red(), []string{`"hook:`}, func(v any) bool {
		changed := false
		keys, _ := v.([]any)
		for i, k := range keys {
			if s, ok := k.(string); ok && strings.HasPrefix(s, "hook:") {
				keys[i], changed = "routine:"+strings.TrimPrefix(s, "hook:"), true
			}
		}
		return changed
	})
}
