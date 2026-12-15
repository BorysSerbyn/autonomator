package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func notificationWords(a *App, _ secrets.Store) error {
	paths := []string{a.Layout.Notifications()}
	dir := filepath.Dir(a.Layout.RemoteNotifications("x"))
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".notifications.json") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	var errs []error
	for _, path := range paths {
		errs = append(errs, leftAsIs(editJSON(path, []string{`"says"`, `"bodySays"`}, func(v any) bool {
			changed := false
			for _, n := range items(field(v, "notifications")) {
				m, ok := n.(map[string]any)
				if !ok {
					continue
				}
				changed = worded(m, "title", "says", 0) || changed
				changed = worded(m, "body", "bodySays", 240) || changed
			}
			return changed
		})))
	}
	return errors.Join(errs...)
}

func worded(m map[string]any, key, from string, limit int) bool {
	was, ok := m[from]
	if !ok {
		return false
	}
	delete(m, from)
	if s, _ := m[key].(string); s != "" {
		return true
	}
	var t said.Text
	if b, err := json.Marshal(was); err != nil || json.Unmarshal(b, &t) != nil || t.IsZero() {
		return true
	}
	text := t.String()
	if r := []rune(text); limit > 0 && len(r) > limit {
		text = string(r[:limit]) + "…"
	}
	m[key] = text
	return true
}
