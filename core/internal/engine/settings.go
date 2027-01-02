package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type configurable interface {
	needsTrust
	chosen() map[string]string
	choose(w looper.Write, change func(chosen map[string]string))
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
	ProviderSettings   = settings.Providers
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
	asks := func(scope string) bool { return q.Scope == EverySetting || q.Scope == scope }
	if asks(AppSettings) {
		states, err := g.appSettings()
		out.States, errs = append(out.States, states...), append(errs, err)
	}
	if asks(ProviderSettings) {
		for n := range g.providersSetUp() {
			if broken(n); n.says() != nil {
				out.States = append(out.States, n.definition.Load().Settings.States()...)
			}
		}
	}
	if asks(AutomationSettings) {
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

type llmProviderListed struct {
	Automation string
	settings.LLMProviderChange
}

func (c *Client) ListLLMProvider(automation string, change settings.LLMProviderChange) error {
	_, err := requested[settings.State](context.Background(), c, &llmProviderListed{automation, change}, io.Discard)
	return err
}

func (a *App) listLLMProviderHere(ctx context.Context, c *llmProviderListed) (settings.State, error) {
	s := &listOfAnAutomation{llmProviderListed: c}
	err := a.graph.does(ctx, s)
	_ = a.graph.readsWhatsOutdated(ctx)
	return s.done, err
}

type listOfAnAutomation struct {
	*llmProviderListed
	done settings.State
}

func (c *listOfAnAutomation) asks(g *graph) ([]*askedChange, error) {
	n, err := g.configurable(c.Automation)
	return asksOf(n, err, c.changes)
}

func (c *listOfAnAutomation) changes(w looper.Write, n configurable) error {
	had, err := n.values()
	if err != nil {
		return err
	}
	key := automations.Key(c.Automation, settings.LLMProvidersField)
	is, err := had.Get(key)
	if err != nil {
		return err
	}
	list, _ := is.Value.(settings.LLMProviders)
	if list, err = list.Changed(c.LLMProviderChange); err != nil {
		return err
	}
	set := &settingOfAnAutomation{settingChanged: &settingChanged{Key: key, Value: list.String()}}
	err = set.changes(w, n)
	c.done = set.done
	return err
}

func (a *App) changeSettingHere(ctx context.Context, c *settingChanged) (settings.State, error) {
	if _, _, own := automations.KeyOf(c.Key); own {
		s := &settingOfAnAutomation{settingChanged: c}
		err := a.graph.does(ctx, s)
		_ = a.graph.readsWhatsOutdated(ctx)
		return s.done, err
	}
	if of, field, ofAProvider := providers.SettingOf(c.Key); ofAProvider {
		if err := a.changeProviderHere(ctx, of, field, c.Value, c.Reset); err != nil {
			return settings.State{}, err
		}
		return a.graph.providerSetting(of, c.Key)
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

func (c *settingOfAnAutomation) asks(g *graph) ([]*askedChange, error) {
	name, _, _ := automations.KeyOf(c.Key)
	n, err := g.configurable(name)
	return asksOf(n, err, c.changes)
}

func (c *settingOfAnAutomation) changes(w looper.Write, n configurable) (err error) {
	name, field, _ := automations.KeyOf(c.Key)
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
	n.choose(w, change)
	if undeclared != nil {
		c.done = settings.State{Setting: settings.Setting{Key: key}, IsDefault: true}
		return nil
	}
	now, _ := n.values()
	c.done, err = now.Get(key)
	return err
}
