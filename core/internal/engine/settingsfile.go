package engine

import (
	"cmp"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SettingsFile struct{ layout Layout }

func OpenSettings(configPath string) SettingsFile { return SettingsFile{LayoutOf(configPath)} }

func (f SettingsFile) List(scope string) ([]settings.State, []installation.Broken, error) {
	st, owners, broken, err := f.layout.settingsStore()
	if err != nil {
		return nil, broken, err
	}
	all, err := st.List()
	if err != nil || scope == "all" {
		return all, broken, err
	}
	kept := all[:0]
	for _, s := range all {
		if cmp.Or(owners[s.Key], "app") == scope {
			kept = append(kept, s)
		}
	}
	return kept, broken, nil
}

func (f SettingsFile) Get(key string) (settings.State, []installation.Broken, error) {
	return f.keyed(func(st settings.Store) (settings.State, error) { return st.Get(key) })
}

func (f SettingsFile) keyed(do func(settings.Store) (settings.State, error)) (settings.State, []installation.Broken, error) {
	st, _, broken, err := f.layout.settingsStore()
	if err != nil {
		return settings.State{}, broken, err
	}
	s, err := do(st)
	return s, broken, err
}

type SettingChange struct {
	State  settings.State        `json:"state"`
	Broken []installation.Broken `json:"broken,omitempty"`
}

type settingChanged struct {
	Key, Value string
	Reset      bool
	Done       SettingChange
}

func (a *App) ChangeSetting(key, value string, reset bool) (SettingChange, error) {
	c, err := asApplied(a, &settingChanged{Key: key, Value: value, Reset: reset})
	return c.Done, err
}

func (a *App) SetSetting(key, value string) (settings.State, error) {
	c, err := a.ChangeSetting(key, value, false)
	return c.State, err
}

func (c *settingChanged) apply(g *graph) (effect, error) {
	return g.configWritten(func() error {
		st, _, broken, err := g.app.Layout.settingsStore()
		c.Done.Broken = broken
		if err != nil {
			return err
		}
		if c.Reset {
			c.Done.State, err = st.Reset(c.Key)
		} else {
			c.Done.State, err = st.Set(c.Key, c.Value)
		}
		return err
	})
}

func (a *App) BackendChosen() (bool, error) {
	st, err := settings.Store{Path: a.Layout.Config()}.Get("llm.backend")
	return err == nil && !st.IsDefault, err
}
