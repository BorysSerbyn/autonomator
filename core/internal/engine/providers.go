package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Provider struct {
	Name        string             `json:"name"`
	Path        string             `json:"path" desc:"Path is its file."`
	Description string             `json:"description,omitempty"`
	InUse       bool               `json:"inUse" desc:"InUse is whether prompts run on it (it's llm.backend)."`
	Kind        string             `json:"kind" desc:"Kind is what runs prompts on it: claude-code, codex, or api, a model API."`
	Enabled     bool               `json:"enabled" desc:"Enabled is false while it's disabled: nothing can run on it, and its file stays."`
	URL         string             `json:"url,omitempty"`
	Model       string             `json:"model,omitempty"`
	Context     int                `json:"context,omitempty"`
	App         string             `json:"app,omitempty"`
	KeepAlive   string             `json:"keepAlive,omitempty"`
	Problems    []runstatus.Reason `json:"problems,omitempty" desc:"Problems are why its file doesn't load."`
}

func (p Provider) To() api.Connection {
	return api.Connection{URL: p.URL, Model: p.Model, Context: p.Context, App: p.App, KeepAlive: p.KeepAlive}
}

func (n *providerNode) listed() Provider {
	p := Provider{Name: n.name, Kind: settings.BackendKind(n.name), Enabled: n.paused.Load() == nil, Path: n.store.file(n.g.app.Layout, n.name), InUse: n.g.app.Settings().String(settings.BackendSetting) == n.name,
		Problems: problem.Reasons(verdictNow(n).Problems)}
	if def := n.definition.Load(); def != nil {
		p.Description, p.URL, p.Model, p.Context, p.App, p.KeepAlive = def.Description(), def.API.URL, def.API.Model, def.API.Context, def.API.App, def.API.KeepAlive
	}
	return p
}

type providersListed struct{}

func (*providersListed) answer(_ context.Context, g *graph) (any, error) {
	out := []Provider{}
	for _, n := range g.providersSetUp() {
		out = append(out, n.listed())
	}
	return out, nil
}

func (c *Client) Providers() ([]Provider, error) {
	return answered[[]Provider](c, &providersListed{})
}

type providerSet struct {
	Name    string
	Fields  map[string]string
	Replace bool
}

func (c *Client) AddProvider(name string, fields map[string]string, replace bool) (Provider, error) {
	return requested[Provider](context.Background(), c, &providerSet{Name: name, Fields: fields, Replace: replace}, io.Discard)
}

func (a *App) setProviderHere(ctx context.Context, x *providerSet) (Provider, error) {
	if err := a.providerNameFree(x.Name); err != nil {
		return Provider{}, err
	}
	if settings.BackendKind(x.Name) == settings.ModelAPI {
		if err := (api.OpenAICompat{BaseURL: x.Fields[api.URLField]}).CheckURL(); err != nil {
			return Provider{}, err
		}
	}
	err := a.writesProvider(ctx, x.Name, x.Replace, func(dir string) error { return providers.Write(dir, x.Name, x.Fields) })
	if err != nil {
		return Provider{}, err
	}
	return a.graph.provider(x.Name).listed(), nil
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
	was := a.graph.provider(name).secretsNow()
	if err := a.writesItsFile(ctx, Providers, name, replace, func() error { return write(a.Layout.Providers()) }); err != nil {
		return err
	}
	kept := a.graph.provider(name).secretsNow()
	left := slices.DeleteFunc(was, func(key string) bool { return slices.Contains(kept, key) })
	if err := deleteSecrets(a.Plugins.Secrets, left); err != nil {
		return fmt.Errorf("its file is written, but the key of the server it had can't be deleted: %w", err)
	}
	return nil
}

func (n *providerNode) secretsNow() []string {
	if n == nil {
		return nil
	}
	return n.ownSecrets()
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

func (g *graph) toChooseFrom(st settings.State) settings.State {
	st.Type, st.Enum, st.EnumHelp = settings.TypeEnum, nil, map[string]string{}
	add := func(name, help string) {
		n := g.provider(name)
		switch {
		case n == nil && g.app.providerNameFree(name) != nil:
			return
		case n == nil:
			help += " (adds it as a provider)"
		case n.paused.Load() != nil:
			help += " (disabled)"
		}
		st.Enum, st.EnumHelp[name] = append(st.Enum, name), help
	}
	for _, kind := range settings.BackendKinds() {
		if kind != settings.ModelAPI {
			add(kind, settings.BackendHelp[kind])
			continue
		}
		for _, n := range g.providersSetUp() {
			if p := n.listed(); p.Kind == kind {
				add(n.name, api.Named(p.URL))
			}
		}
		for _, known := range api.ToStartFrom() {
			if g.provider(known.Connection) == nil {
				add(known.Connection, known.Name)
			}
		}
	}
	return st
}

func toStartWith(name string) map[string]string {
	known := api.ToStartFrom()
	if i := slices.IndexFunc(known, func(k api.KnownAPI) bool { return k.Connection == name }); i >= 0 {
		return known[i].Fields()
	}
	return nil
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

func (a *App) chooseBackendHere(ctx context.Context, name string) error {
	_ = a.graph.settle(ctx)
	st, err := a.graph.appSetting(settings.BackendSetting)
	if err != nil {
		return err
	}
	if _, err := st.Parse(name); err != nil {
		return err
	}
	if name = strings.TrimSpace(name); a.graph.provider(name) != nil {
		return nil
	}
	return a.writesProvider(ctx, name, false, func(dir string) error { return providers.Write(dir, name, toStartWith(name)) })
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
