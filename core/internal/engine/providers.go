package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type providerSet struct {
	Name    string
	Fields  map[string]string
	Replace bool
}

func (c *Client) AddProvider(name string, fields map[string]string, replace bool) (Provider, error) {
	return requested[Provider](context.Background(), c, &providerSet{Name: name, Fields: fields, Replace: replace}, io.Discard)
}

func (c *Client) EnableProvider(name string, on bool) error {
	if _, err := c.SetEnabled(Providers, name, on); err != nil {
		return err
	}
	c.asksToCheck(Providers.node(name))
	return nil
}

func (a *App) setProviderHere(ctx context.Context, x *providerSet) error {
	if err := a.providerNameFree(x.Name); err != nil {
		return err
	}
	if settings.BackendKind(x.Name) == settings.ModelAPI {
		if err := (api.OpenAICompat{BaseURL: x.Fields[api.URLField]}).CheckURL(); err != nil {
			return err
		}
	}
	return a.writesProvider(ctx, x.Name, x.Replace, func(dir string) error { return providers.Write(dir, x.Name, x.Fields) })
}

func (a *App) providerNameFree(name string) error {
	if err := providers.Nameable(name); err != nil {
		return err
	}
	if a.graph.provider(name) != nil {
		return nil
	}
	if _, taken := a.signIns().Find(name); taken {
		return said.Errorf("%s is already a sign-in's name (`%s`): give the provider another", name, said.Cmd("auth", "login", name))
	}
	return nil
}

func (a *App) writesProvider(ctx context.Context, name string, replace bool, write func(dir string) error) error {
	_ = a.graph.settle(ctx)
	had := a.graph.provider(name) != nil
	if err := a.writesItsFile(ctx, Providers, name, replace, func() error { return write(a.Layout.Providers()) }); err != nil {
		return err
	}
	n := a.graph.provider(name)
	left := n.formerKeys(had)
	if len(left) == 0 {
		return nil
	}
	if err := deleteSecrets(a.Plugins.Secrets, left); err != nil {
		return fmt.Errorf("its file is written, but the key of the server it had can't be deleted: %w", err)
	}
	return a.change(&formerKeysDeleted{n})
}

func (a *App) changeProviderHere(ctx context.Context, name, field, value string, reset bool) error {
	if a.graph.provider(name) == nil {
		return a.graph.missing(Providers, name)
	}
	return a.writesProvider(ctx, name, true, func(dir string) error {
		if reset {
			return providers.Reset(dir, name, field)
		}
		return providers.Set(dir, name, field, value)
	})
}

func (g *graph) providerSettings(name string) (settings.Values, error) {
	n := g.provider(name)
	if n == nil {
		return settings.Values{}, g.missing(Providers, name)
	}
	if def := n.definition.Load(); def != nil {
		return def.Settings, nil
	}
	return settings.Values{}, n.notLoading(false).Err()
}

func (g *graph) providerSetting(name, key string) (settings.State, error) {
	v, err := g.providerSettings(name)
	if err != nil {
		return settings.State{}, err
	}
	return v.Get(key)
}

func (g *graph) appSettings() ([]settings.State, error) {
	v, err := g.app.settingsRead()
	states := slices.DeleteFunc(v.States(), func(st settings.State) bool { return st.Unlisted })
	for i, st := range states {
		if st.Key == settings.BackendSetting {
			states[i] = g.toChooseFrom(st)
		}
	}
	return states, err
}

func (g *graph) appSetting(key string) (settings.State, error) {
	v, err := g.app.settingsRead()
	if err != nil {
		return settings.State{}, err
	}
	st, err := v.Get(key)
	if err == nil && key == settings.BackendSetting {
		st = g.toChooseFrom(st)
	}
	return st, err
}

var errNoModels = errors.New("only a provider says which models it has")

func (a *App) servedBy(ctx context.Context, name string) (llm.Served, error) {
	if a.graph.provider(name) == nil {
		return llm.Served{}, a.graph.missing(Providers, name)
	}
	s, serves := a.backendNamed(name).(llm.ServesModels)
	if !serves {
		return llm.Served{}, errNoModels
	}
	return s.Served(ctx), nil
}

func (g *graph) chosenProvider() *providerNode {
	return g.provider(g.app.Settings().String(settings.BackendSetting))
}
