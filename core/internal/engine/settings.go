package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configurable interface {
	needsTrust
	chosen() map[string]string
	choose(change func(chosen map[string]string))
	values() (settings.Values, error)
	valuesOf(x Installation) (settings.Values, error)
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

func (c *Client) ListSettings(scope string) (SettingsFound, error) {
	return answered[SettingsFound](c, &settingsAsked{Scope: scope})
}

func (c *Client) ListSettingsOf(name string) (SettingsFound, error) {
	return answered[SettingsFound](c, &settingsAsked{Of: name})
}

func (q *settingsAsked) answer(_ context.Context, g *graph) (any, error) {
	var out SettingsFound
	var errs []error
	add := func(v settings.Values, err error) {
		out.States, errs = append(out.States, v.States()...), append(errs, err)
	}
	broken := func(o definedByFile) {
		if b := brokenOf(o); b != nil {
			out.Broken = append(out.Broken, *b)
		}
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
		states, err := g.appSettings()
		out.States, errs = append(out.States, states...), append(errs, err)
		for n := range g.providersSetUp() {
			if broken(n); n.says() != nil {
				out.States = append(out.States, n.definition.Load().Set()...)
			}
		}
	}
	if q.Scope != AppSettings {
		for n := range installed[configurable](g) {
			broken(n)
			add(n.values())
		}
	}
	return out, errors.Join(errs...)
}

type settingAsked struct{ Key string }

func (c *Client) GetSetting(key string) (settings.State, error) {
	return answered[settings.State](c, &settingAsked{key})
}

func (q *settingAsked) answer(_ context.Context, g *graph) (any, error) {
	if of, _, ofAProvider := providers.SettingOf(q.Key); ofAProvider {
		return g.providerSetting(of, q.Key)
	}
	name, field, own := automations.KeyOf(q.Key)
	if !own {
		return g.appSetting(q.Key)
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
}

func (c *Client) ChangeSetting(key, value string, reset bool) (settings.State, error) {
	return requested[settings.State](context.Background(), c, &settingChanged{Key: key, Value: value, Reset: reset}, io.Discard)
}

func (c *Client) SetSetting(key, value string) (settings.State, error) {
	return c.ChangeSetting(key, value, false)
}

func (a *App) changeSettingHere(ctx context.Context, c *settingChanged) (settings.State, error) {
	if _, _, own := automations.KeyOf(c.Key); own {
		s := &settingOfAnAutomation{settingChanged: c}
		err := a.graph.writer.applyAndAwait(ctx, s)
		_ = a.graph.checkWhatsDue(ctx)
		return s.done, err
	}
	if of, field, ofAProvider := providers.SettingOf(c.Key); ofAProvider {
		if err := a.changeProviderHere(ctx, of, field, c.Value, c.Reset); err != nil {
			return settings.State{}, err
		}
		return a.graph.providerSetting(of, c.Key)
	}
	if c.Key == settings.BackendSetting && !c.Reset {
		if err := a.chooseBackendHere(ctx, c.Value); err != nil {
			return settings.State{}, err
		}
	}
	err := a.writesTheConfig(ctx, func() error {
		st := settings.Store{Path: a.Layout.Config()}
		if c.Reset {
			return st.Reset(c.Key)
		}
		return st.Set(c.Key, c.Value)
	})
	if err != nil {
		return settings.State{}, err
	}
	return a.graph.appSetting(c.Key)
}

type settingOfAnAutomation struct {
	*settingChanged
	done settings.State
}

func (c *settingOfAnAutomation) apply(g *graph) error {
	name, field, _ := automations.KeyOf(c.Key)
	n, err := g.configurable(name)
	if err != nil {
		return err
	}
	key := automations.Key(name, field)
	had, _ := n.values()
	setting, undeclared := had.Get(key)
	if _, kept := n.chosen()[field]; undeclared != nil && (!c.Reset || !kept) {
		return undeclared
	}
	change := func(chosen map[string]string) { delete(chosen, field) }
	if !c.Reset {
		v, err := setting.Parse(c.Value)
		if err != nil {
			return err
		}
		change = func(chosen map[string]string) { chosen[field] = setting.Text(v) }
	}
	n.choose(change)
	if undeclared != nil {
		c.done = settings.State{Setting: settings.Setting{Key: key}, IsDefault: true}
		return nil
	}
	now, _ := n.values()
	c.done, err = now.Get(key)
	return err
}
