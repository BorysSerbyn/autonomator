package engine

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func completeRecords(a *App, _ secrets.Store) error {
	paths, err := filepath.Glob(filepath.Join(a.Layout.History(), "*", "*.json"))
	if err != nil {
		return err
	}
	var errs []error
	for _, path := range paths {
		id := filepath.Base(filepath.Dir(path)) + "/" + strings.TrimSuffix(filepath.Base(path), ".json")
		errs = append(errs, editJSON(path, []string{`"startedAt"`}, func(v any) bool { return completeRecord(v, id) }))
	}
	return errors.Join(errs...)
}

func completeRecord(v any, id string) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	raw, _ := json.Marshal(m)
	var e struct {
		Occurrence, Error string
		For               *time.Time
		StartedAt         time.Time
		Outcome           runstatus.Outcome
		Events            []occurrence.Observed
	}
	if json.Unmarshal(raw, &e) != nil {
		return false
	}
	changed := false
	set := func(key string, value any) { m[key], changed = value, true }
	if m["id"] == nil || m["id"] == "" {
		set("id", id)
	}
	at := e.StartedAt
	if e.For != nil {
		at = *e.For
	}
	switch t, err := time.Parse(time.RFC3339, e.Occurrence); {
	case err == nil:
		set("occurrence", occurrence.Key(t))
	case e.Occurrence != "":
	case len(e.Events) > 0:
		set("occurrence", occurrence.Of("", "", e.Events...).Key())
	default:
		set("occurrence", occurrence.Key(at))
	}
	if e.Outcome == "" {
		switch {
		case strings.Contains(e.Error, "needs re-authentication"):
			set("outcome", runstatus.OutcomeNeedsReauth)
			set("reason", e.Error)
		case e.Error != "":
			set("outcome", runstatus.OutcomeFailed)
			set("reason", e.Error)
		default:
			set("outcome", runstatus.OutcomeSuccess)
		}
	}
	for _, gone := range []string{"error", "kind"} {
		if _, has := m[gone]; has {
			delete(m, gone)
			changed = true
		}
	}
	return changed
}

func notificationSources(a *App, _ secrets.Store) error {
	paths, _ := filepath.Glob(filepath.Join(a.Layout.in("remotes"), "*.notifications.json"))
	var errs []error
	for _, path := range append(paths, a.Layout.Notifications()) {
		errs = append(errs, editJSON(path, []string{`"kind"`}, func(v any) bool {
			list, _ := field(v, "notifications").([]any)
			if list == nil {
				return false
			}
			kept := []any{}
			for _, n := range list {
				m, ok := n.(map[string]any)
				if !ok {
					continue
				}
				switch m["kind"] {
				case "run", "acknowledge":
					m["source"] = "run"
				case "failure", "app":
					m["source"] = "system"
				default:
					continue
				}
				delete(m, "kind")
				kept = append(kept, m)
			}
			v.(map[string]any)["notifications"] = kept
			return true
		}))
	}
	return errors.Join(errs...)
}

func untrustedKeys(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.Trust(), []string{`"consents"`, `"permissions"`, `"holds"`}, func(v any) bool {
		changed := false
		for _, rec := range items(field(v, "installations")) {
			if m, ok := rec.(map[string]any); ok {
				for _, gone := range []string{"consents", "permissions", "holds"} {
					if _, has := m[gone]; has {
						delete(m, gone)
						changed = true
					}
				}
			}
		}
		return changed
	})
}

func unmetByName(a *App, _ secrets.Store) error {
	return editJSON(a.Layout.Unmet(), []string{"engine."}, func(v any) bool {
		m, ok := v.(map[string]any)
		changed := false
		for _, list := range m {
			keys, _ := list.([]any)
			for i, k := range keys {
				was, _ := k.(string)
				if f := strings.Fields(was); len(f) == 3 && strings.HasPrefix(f[0], "engine.") {
					keys[i], changed = f[1], true
					if f[2] == "off=true" {
						keys[i] = f[1] + " off"
					}
				}
			}
		}
		return ok && changed
	})
}

func notificationTargets(a *App, _ secrets.Store) error {
	paths, _ := filepath.Glob(filepath.Join(a.Layout.in("remotes"), "*.notifications.json"))
	var errs []error
	for _, path := range append(paths, a.Layout.Notifications()) {
		errs = append(errs, editJSON(path, []string{`"notifications"`}, func(v any) bool {
			changed := false
			for _, n := range items(field(v, "notifications")) {
				m, ok := n.(map[string]any)
				if !ok || m["action"] != nil {
					continue
				}
				if m["routine"] != nil {
					m["section"] = Routines.Name()
					if m["hook"] == true {
						m["section"] = Hooks.Name()
					}
				}
				delete(m, "hook")
				t := runstatus.Target{}
				t.URL, _ = m["url"].(string)
				t.Routine, _ = m["routine"].(string)
				t.Run, _ = m["run"].(string)
				t.Stream, _ = m["stream"].(string)
				t.Gaps, _ = m["gaps"].(bool)
				otherwise := "show-app"
				if m["update"] == true {
					otherwise = "show-updates"
				}
				if m["setup"] == true {
					otherwise = "show-setup"
				}
				m["action"] = t.Aimed(otherwise).Action
				delete(m, "update")
				delete(m, "setup")
				changed = true
			}
			return changed
		}))
	}
	return errors.Join(errs...)
}
