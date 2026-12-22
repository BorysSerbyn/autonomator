package engine

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

var (
	formerSettingKey  = regexp.MustCompile(`^(` + formerRoutines + `|` + formerHooks + `)\.([^.]+)\.(.+)$`)
	formerSettingLine = regexp.MustCompile(`(?m)^[ \t]*["']?(?:` + formerRoutines + `|` + formerHooks + `)\.[^.\s"']+\.`)
)

func automationsOwnState(a *App, _ secrets.Store) error {
	l := a.Layout
	saved, err := (settings.Store{Path: l.Config()}).Saved()
	former := settingsOfEach(saved)
	if raw, _ := os.ReadFile(l.Config()); len(former) == 0 && (err == nil || !formerSettingLine.Match(raw)) {
		return nil
	}
	if a.graph != nil {
		return leftAsIs(errWaitsForStart)
	}
	if err != nil {
		return leftAsIs(fmt.Errorf("the settings of each automation, which the config file has: %w", err))
	}
	var done []string
	for _, name := range slices.Sorted(maps.Keys(former)) {
		sections := former[name]
		used := l.formerSection(name)
		if used == "" {
			used = formerHooks
			if sections[formerRoutines] != nil {
				used = formerRoutines
			}
		}
		chosen := map[string]string{}
		for section, set := range sections {
			for field, v := range set {
				key := section + "." + name + "." + field
				text, writable := settingText(v)
				switch {
				case section != used:
					logf("dropped %s: %v, which %s doesn't use since its trigger changed", key, v, name)
				case writable:
					chosen[field] = text
				default:
					continue
				}
				done = append(done, key)
			}
		}
		if len(chosen) == 0 {
			continue
		}
		err := giveState(l, name, "settings", func(had map[string]string) map[string]string {
			maps.Copy(chosen, had)
			return chosen
		})
		if err != nil {
			return err
		}
	}
	return leftAsIs(dropSettings(l.Config(), func(key string) bool { return slices.Contains(done, key) }))
}

func settingsOfEach(saved map[string]any) (ofEach map[string]map[string]map[string]any) {
	ofEach = map[string]map[string]map[string]any{}
	for key, v := range saved {
		m := formerSettingKey.FindStringSubmatch(key)
		if m == nil || !names.Valid(m[2]) {
			continue
		}
		section, name, field := m[1], m[2], m[3]
		if ofEach[name] == nil {
			ofEach[name] = map[string]map[string]any{}
		}
		if ofEach[name][section] == nil {
			ofEach[name][section] = map[string]any{}
		}
		ofEach[name][section][field] = v
	}
	return ofEach
}

func settingText(v any) (text string, writable bool) {
	switch v := v.(type) {
	case nil, map[string]any:
		return "", false
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			s, ok := item.(string)
			if !ok || s == "" || strings.Contains(s, ",") {
				return "", false
			}
			items[i] = s
		}
		return strings.Join(items, ","), true
	}
	return settings.Setting{}.Text(v), true
}

func giveState[T any](l Layout, name, field string, now func(had T) T) error {
	path := l.StateOf(Hooks.key(name))
	entry, err := atomicfile.ReadStates(path)
	had, bad := atomicfile.Load[T](entry, field)
	if err != nil || bad != nil {
		if err := l.setAside(path, false, l.startsAfresh(path)); err != nil {
			return err
		}
		entry, had = atomicfile.States{}, *new(T)
	}
	if entry[field], err = json.Marshal(now(had)); err != nil {
		return err
	}
	return atomicfile.WriteJSON(path, entry)
}

func (l Layout) formerSection(name string) string {
	if d, err := l.parsed(name); err == nil {
		return d.Section()
	}
	switch rec := l.trustedAs(name); {
	case rec == nil:
		return ""
	case rec.Trigger != nil:
		return formerHooks
	}
	return formerRoutines
}

func (l Layout) parsed(name string) (automations.Definition, error) {
	path := automations.Path(l.Automations(), name)
	raw, err := os.ReadFile(path)
	if err != nil {
		return automations.Definition{}, err
	}
	src, _ := withoutEnabled(string(raw))
	return automations.Parse(name, path, src)
}

func (l Layout) trustedAs(name string) *trust.Record {
	entry, _ := atomicfile.ReadStates(l.StateOf(Hooks.key(name)))
	rec, _ := atomicfile.Load[*trust.Record](entry, "trust")
	return rec
}
