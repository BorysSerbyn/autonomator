package engine

import (
	"encoding/json"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func notificationWords(a *App, _ secrets.Store) error {
	var errs []error
	for _, path := range notificationFiles(a) {
		errs = append(errs, leftAsIs(editJSON(path, []string{`"says"`, `"bodySays"`}, func(v any) bool {
			changed := false
			for _, n := range items(field(v, "notifications")) {
				m, ok := n.(map[string]any)
				if !ok {
					continue
				}
				changed = worded(m, "title", "says", nil) || changed
				changed = worded(m, "body", "bodySays", cutBody) || changed
			}
			return changed
		})))
	}
	return errors.Join(errs...)
}

func worded(m map[string]any, key, from string, finish func(string) string) bool {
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
	if finish != nil {
		text = finish(text)
	}
	m[key] = text
	return true
}

func cutBody(s string) string {
	if r := []rune(s); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return s
}
