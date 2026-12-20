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

func (f SettingsFile) keyed(do func(settings.Store) (settings.State, error)) (settings.State, []installation.Broken, error) {
	st, _, skipped, err := f.layout.settingsStore()
	if err != nil {
		return settings.State{}, skipped, err
	}
	s, err := do(st)
	return s, skipped, err
}

type SettingChange struct {
	State   settings.State `json:"state"`
	Skipped []string       `json:"skipped,omitempty"`
}

type settingChanged struct {
	configChange
	Key, Value string
	Reset      bool
	done       SettingChange
}

func (a *App) ChangeSetting(key, value string, reset bool) (SettingChange, error) {
	return answered[SettingChange](a, &settingChanged{Key: key, Value: value, Reset: reset})
}

func (a *App) SetSetting(key, value string) (settings.State, error) {
	c, err := a.ChangeSetting(key, value, false)
	return c.State, err
}

func (c *settingChanged) apply(g *graph) error {
	return g.app.configWritten(func() error {
		st, _, skipped, err := g.app.Layout.settingsStore()
		for _, b := range skipped {
			c.done.Skipped = append(c.done.Skipped, b.Error())
		}
		if err != nil {
			return err
		}
		if c.Reset {
			c.done.State, err = st.Reset(c.Key)
		} else {
			c.done.State, err = st.Set(c.Key, c.Value)
		}
		return err
	})
}

func (c *settingChanged) result(err error) (any, error) { return c.done, err }

func (a *App) BackendChosen() (bool, error) {
	st, err := settings.Store{Path: a.Layout.Config()}.Get("llm.backend")
	return err == nil && !st.IsDefault, err
}
