package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type SettingsFound struct {
	States []settings.State      `json:"states"`
	Broken []installation.Broken `json:"broken,omitempty"`
}

const (
	EverySetting       = "all"
	AppSettings        = "app"
	AutomationSettings = automationsDir
)

type settingsAsked struct{ Scope, Of string }

func (a *App) ListSettings(scope string) (SettingsFound, error) {
	return answered[SettingsFound](a, &settingsAsked{Scope: scope})
}

func (a *App) ListSettingsOf(name string) (SettingsFound, error) {
	return answered[SettingsFound](a, &settingsAsked{Of: name})
}

func (q *settingsAsked) answer(_ context.Context, g *graph) (any, error) {
	var out SettingsFound
	var errs []error
	add := func(v settings.Values, err error) {
		out.States, errs = append(out.States, v.States()...), append(errs, err)
	}
	if q.Of != "" {
		n, def, err := g.configurable(q.Of)
		if err != nil {
			return out, err
		}
		add(n.valuesOf(def))
		return out, errors.Join(errs...)
	}
	if q.Scope != AutomationSettings {
		add(g.app.settingsRead())
	}
	if q.Scope != AppSettings {
		for _, n := range installed[*automation](g) {
			if def := n.definition.Load(); def != nil {
				add(n.valuesOf(def))
			} else if b := brokenOf(n); b != nil {
				out.Broken = append(out.Broken, *b)
			}
		}
	}
	return out, errors.Join(errs...)
}

type settingAsked struct{ Key string }

func (a *App) GetSetting(key string) (settings.State, error) {
	return answered[settings.State](a, &settingAsked{key})
}

func (q *settingAsked) answer(_ context.Context, g *graph) (any, error) {
	v, key, err := g.valuesHaving(q.Key)
	if err != nil {
		return nil, err
	}
	return v.Get(key)
}

func (g *graph) valuesHaving(key string) (v settings.Values, as string, err error) {
	name, field, own := automations.KeyOf(key)
	if !own {
		v, err = g.app.settingsRead()
		return v, key, err
	}
	n, def, err := g.configurable(name)
	if err != nil {
		return v, key, err
	}
	v, err = n.valuesOf(def)
	return v, automations.Key(name, field), err
}

type settingChanged struct {
	Key, Value string
	Reset      bool
	Done       settings.State
}

func (a *App) ChangeSetting(key, value string, reset bool) (settings.State, error) {
	c, err := asApplied(a, &settingChanged{Key: key, Value: value, Reset: reset})
	return c.Done, err
}

func (a *App) SetSetting(key, value string) (settings.State, error) {
	return a.ChangeSetting(key, value, false)
}

func (c *settingChanged) apply(g *graph) (did effect, err error) {
	if _, _, own := automations.KeyOf(c.Key); own {
		did, err = c.ofAnAutomation(g)
	} else {
		did, err = c.ofTheApp(g)
	}
	if err != nil {
		return did, err
	}
	v, key, _ := g.valuesHaving(c.Key)
	c.Done, err = v.Get(key)
	return did, err
}

func (c *settingChanged) ofTheApp(g *graph) (effect, error) {
	return g.configWritten(func() error {
		st := settings.Store{Path: g.app.Layout.Config()}
		if c.Reset {
			return st.Reset(c.Key)
		}
		return st.Set(c.Key, c.Value)
	})
}

func (c *settingChanged) ofAnAutomation(g *graph) (effect, error) {
	name, field, _ := automations.KeyOf(c.Key)
	n, def, err := g.configurable(name)
	if err != nil {
		return effect{}, err
	}
	had, _ := n.valuesOf(def)
	setting, err := had.Get(automations.Key(name, field))
	if err != nil {
		return effect{}, err
	}
	if c.Reset {
		return n.choose(func(chosen map[string]string) { delete(chosen, field) }), nil
	}
	v, err := setting.Parse(c.Value)
	if err != nil {
		return effect{}, err
	}
	return n.choose(func(chosen map[string]string) { chosen[field] = setting.Text(v) }), nil
}
