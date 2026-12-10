package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SettingsFile struct{ layout Layout }

func OpenSettings(configPath string) SettingsFile { return SettingsFile{LayoutOf(configPath)} }

func settingScope(key string) string {
	switch {
	case strings.HasPrefix(key, "routines."):
		return "routines"
	case strings.HasPrefix(key, "hooks."), strings.HasPrefix(key, "streams."):
		return "hooks"
	default:
		return "app"
	}
}

func (f SettingsFile) List(scope string) ([]settings.State, []Broken, error) {
	st, skipped, err := f.layout.settingsStore()
	if err != nil {
		return nil, skipped, err
	}
	all, err := st.List()
	if err != nil || scope == "all" {
		return all, skipped, err
	}
	kept := all[:0]
	for _, s := range all {
		if settingScope(s.Key) == scope {
			kept = append(kept, s)
		}
	}
	return kept, skipped, nil
}

func (f SettingsFile) Get(key string) (settings.State, []Broken, error) {
	return f.keyed(key, func(st settings.Store) (settings.State, error) { return st.Get(key) })
}

func (f SettingsFile) Set(key, value string) (settings.State, []Broken, error) {
	return f.keyed(key, func(st settings.Store) (settings.State, error) { return st.Set(key, value) })
}

func (f SettingsFile) Reset(key string) (settings.State, []Broken, error) {
	return f.keyed(key, func(st settings.Store) (settings.State, error) { return st.Reset(key) })
}

func (f SettingsFile) keyed(key string, do func(settings.Store) (settings.State, error)) (settings.State, []Broken, error) {
	if err := f.programKey(key); err != nil {
		return settings.State{}, nil, err
	}
	st, skipped, err := f.layout.settingsStore()
	if err != nil {
		return settings.State{}, skipped, err
	}
	s, err := do(st)
	return s, skipped, err
}

func (f SettingsFile) programKey(key string) error {
	rest, ok := strings.CutPrefix(key, "routines.")
	if !ok {
		return nil
	}
	name, field, _ := strings.Cut(rest, ".")
	field, _, _ = strings.Cut(field, ".")
	if !programs.In(f.layout.Programs()).Exists(name) || slices.Contains(settings.ProgramFields, field) {
		return nil
	}
	return fmt.Errorf("%s is a program: %s is an LLM routine's setting (a program's are %s)", name, field, strings.Join(settings.ProgramFields, ", "))
}

func (a *App) SetSetting(key, value string) (settings.State, error) {
	return settings.Store{Path: a.Layout.Config()}.Set(key, value)
}

func (a *App) BackendChosen() (bool, error) {
	st, err := settings.Store{Path: a.Layout.Config()}.Get("llm.backend")
	return err == nil && !st.IsDefault, err
}
