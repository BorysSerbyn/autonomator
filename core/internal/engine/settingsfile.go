package engine

import (
	"cmp"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SettingsFile struct{ layout Layout }

func OpenSettings(configPath string) SettingsFile { return SettingsFile{LayoutOf(configPath)} }

func (f SettingsFile) List(scope string) ([]settings.State, []installation.Broken, error) {
	st, owners, skipped, err := f.layout.settingsStore()
	if err != nil {
		return nil, skipped, err
	}
	all, err := st.List()
	if err != nil || scope == "all" {
		return all, skipped, err
	}
	kept := all[:0]
	for _, s := range all {
		if cmp.Or(owners[s.Key], "app") == scope {
			kept = append(kept, s)
		}
	}
	return kept, skipped, nil
}

func (f SettingsFile) Get(key string) (settings.State, []installation.Broken, error) {
	return f.keyed(func(st settings.Store) (settings.State, error) { return st.Get(key) })
}

func (f SettingsFile) Set(key, value string) (settings.State, []installation.Broken, error) {
	return f.keyed(func(st settings.Store) (settings.State, error) { return st.Set(key, value) })
}

func (f SettingsFile) Reset(key string) (settings.State, []installation.Broken, error) {
	return f.keyed(func(st settings.Store) (settings.State, error) { return st.Reset(key) })
}

func (f SettingsFile) keyed(do func(settings.Store) (settings.State, error)) (settings.State, []installation.Broken, error) {
	st, _, skipped, err := f.layout.settingsStore()
	if err != nil {
		return settings.State{}, skipped, err
	}
	s, err := do(st)
	return s, skipped, err
}

func (a *App) SetSetting(key, value string) (settings.State, error) {
	defer a.Reread()
	return settings.Store{Path: a.Layout.Config()}.Set(key, value)
}

func (a *App) BackendChosen() (bool, error) {
	st, err := settings.Store{Path: a.Layout.Config()}.Get("llm.backend")
	return err == nil && !st.IsDefault, err
}
