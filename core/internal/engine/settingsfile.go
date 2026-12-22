package engine

import (
	"cmp"
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SettingsFound struct {
	States []settings.State      `json:"states"`
	Broken []installation.Broken `json:"broken,omitempty"`
}

type settingsAsked struct{ Scope, Of, Key string }

func (a *App) ListSettings(scope string) (SettingsFound, error) {
	return answered[SettingsFound](a, &settingsAsked{Scope: scope})
}

func (a *App) ListSettingsOf(name string) (SettingsFound, error) {
	return answered[SettingsFound](a, &settingsAsked{Of: name})
}

func (a *App) GetSetting(key string) (SettingChange, error) {
	found, err := answered[SettingsFound](a, &settingsAsked{Key: key})
	if err != nil {
		return SettingChange{}, err
	}
	return SettingChange{State: found.States[0], Broken: found.Broken}, nil
}

func (q *settingsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.app
	st, owners, broken, err := a.settingsStore()
	if err != nil {
		return SettingsFound{}, err
	}
	out := SettingsFound{Broken: broken}
	if q.Key != "" {
		s, err := st.Get(q.Key)
		out.States = []settings.State{s}
		return out, err
	}
	kept := func(s settings.State) bool { return q.Scope == "all" || cmp.Or(owners[s.Key], "app") == q.Scope }
	if q.Of != "" {
		x, err := a.find(installedStores[0], q.Of)
		if err != nil {
			return out, err
		}
		own := x.Settings()
		kept = func(s settings.State) bool {
			return slices.ContainsFunc(own, func(d settings.Setting) bool { return d.Key == s.Key })
		}
	}
	all, err := st.List()
	out.States = slices.DeleteFunc(all, func(s settings.State) bool { return !kept(s) })
	return out, err
}

func (a *App) settingsStore() (st settings.Store, owners map[string]string, broken []installation.Broken, err error) {
	st, owners = a.settingsWith(nil), map[string]string{}
	for _, s := range installedStores {
		found, unread, err := a.load(s)
		if err != nil {
			return st, owners, nil, err
		}
		broken = append(broken, unread...)
		for _, x := range found {
			for _, def := range x.Settings() {
				st.Extra, owners[def.Key] = append(st.Extra, def), x.Section()
			}
		}
	}
	return st, owners, broken, nil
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
		st, _, broken, err := g.app.settingsStore()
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
