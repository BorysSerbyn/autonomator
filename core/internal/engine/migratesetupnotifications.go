package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func setupNotifications(a *App, _ secrets.Store) error {
	return leftAsIs(editJSON(a.Layout.formerNotifications(), []string{`"show-setup"`}, func(v any) bool {
		list := items(field(v, "notifications"))
		kept := []any{}
		for _, n := range list {
			if field(n, "action") != "show-setup" {
				kept = append(kept, n)
			}
		}
		if len(kept) == len(list) {
			return false
		}
		v.(map[string]any)["notifications"] = kept
		return true
	}))
}
