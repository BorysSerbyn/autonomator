package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configurable interface {
	UserDefined
	chosen() map[string]string
	choose(change func(chosen map[string]string)) effect
	values() (settings.Values, error)
}

func (g *graph) configurable(name string) (configurable, error) {
	o, err := g.owner(name)
	if err != nil {
		return nil, err
	}
	if b := brokenOf(o); b != nil && o.defined() == nil {
		return nil, *b
	}
	n, ok := o.(configurable)
	if !ok {
		return nil, fmt.Errorf("%s has no settings", name)
	}
	return n, nil
}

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
		n, err := g.configurable(q.Of)
		if err != nil {
			return out, err
		}
		add(n.values())
		return out, errors.Join(errs...)
	}
	if q.Scope != AutomationSettings {
		add(g.app.settingsRead())
	}
	if q.Scope != AppSettings {
		for _, n := range installed[configurable](g) {
			if b := brokenOf(n); b != nil {
				out.Broken = append(out.Broken, *b)
			}
			add(n.values())
		}
	}
	return out, errors.Join(errs...)
}

type settingAsked struct{ Key string }

func (a *App) GetSetting(key string) (settings.State, error) {
	return answered[settings.State](a, &settingAsked{key})
}

func (q *settingAsked) answer(_ context.Context, g *graph) (any, error) {
	name, field, own := automations.KeyOf(q.Key)
	if !own {
		v, err := g.app.settingsRead()
		if err != nil {
			return nil, err
		}
		return v.Get(q.Key)
	}
	n, err := g.configurable(name)
	if err != nil {
		return nil, err
	}
	v, err := n.values()
	if err != nil {
		return nil, err
	}
	return v.Get(automations.Key(name, field))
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

func (c *settingChanged) apply(g *graph) (effect, error) {
	if name, field, own := automations.KeyOf(c.Key); own {
		return c.ofAnAutomation(g, name, field)
	}
	did, err := g.configWritten(func() error {
		st := settings.Store{Path: g.app.Layout.Config()}
		if c.Reset {
			return st.Reset(c.Key)
		}
		return st.Set(c.Key, c.Value)
	})
	if err == nil {
		c.Done, err = g.app.Settings().Get(c.Key)
	}
	return did, err
}

func (c *settingChanged) ofAnAutomation(g *graph, name, field string) (effect, error) {
	n, err := g.configurable(name)
	if err != nil {
		return effect{}, err
	}
	key := automations.Key(name, field)
	had, _ := n.values()
	setting, undeclared := had.Get(key)
	if _, kept := n.chosen()[field]; undeclared != nil && (!c.Reset || !kept) {
		return effect{}, undeclared
	}
	change := func(chosen map[string]string) { delete(chosen, field) }
	if !c.Reset {
		v, err := setting.Parse(c.Value)
		if err != nil {
			return effect{}, err
		}
		change = func(chosen map[string]string) { chosen[field] = setting.Text(v) }
	}
	did := n.choose(change)
	if undeclared != nil {
		c.Done = settings.State{Setting: settings.Setting{Key: key}, IsDefault: true}
		return did, nil
	}
	now, _ := n.values()
	c.Done, err = now.Get(key)
	return did, err
}
