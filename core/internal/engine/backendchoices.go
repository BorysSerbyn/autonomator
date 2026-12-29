package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type BackendChoice struct {
	Name, Help string
	App        string
	New        bool
	Fields     map[string]string
}

type BackendChoices struct {
	Each []BackendChoice
	None bool
}

type backendChoicesAsked struct{}

func (*backendChoicesAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.backendChoices(), nil
}

func (c *Client) BackendChoices() (BackendChoices, error) {
	return answered[BackendChoices](c, &backendChoicesAsked{})
}

type apiChoiceAsked struct{ URL string }

func (q *apiChoiceAsked) answer(_ context.Context, g *graph) (any, error) {
	if err := (api.OpenAICompat{BaseURL: q.URL}).CheckURL(); err != nil {
		return nil, err
	}
	return g.apiChoice(api.KnownAPI{URL: q.URL, Connection: providers.NameFor(q.URL)}), nil
}

func (c *Client) APIChoice(url string) (BackendChoice, error) {
	return answered[BackendChoice](c, &apiChoiceAsked{url})
}

func (g *graph) backendChoices() BackendChoices {
	c := BackendChoices{None: !g.app.providerEnabled()}
	for _, kind := range settings.BackendKinds() {
		if kind == settings.ModelAPI {
			c.Each = append(c.Each, g.apiChoices()...)
		} else if n := g.provider(kind); n != nil {
			c.Each = append(c.Each, n.choice())
		} else if g.app.providerNameFree(kind) == nil {
			c.Each = append(c.Each, newChoice(kind, settings.BackendHelp[kind]))
		}
	}
	return c
}

func (g *graph) apiChoices() (each []BackendChoice) {
	for n := range g.providersSetUp() {
		if settings.BackendKind(n.name) == settings.ModelAPI {
			each = append(each, n.choice())
		}
	}
	for _, known := range api.KnownAPIs {
		if c := g.apiChoice(known); c.New {
			each = append(each, c)
		}
	}
	return each
}

func (g *graph) apiChoice(known api.KnownAPI) BackendChoice {
	for n := range g.providersSetUp() {
		if def := n.definition.Load(); def != nil && known.Is(def.API) {
			return n.choice()
		}
	}
	c := newChoice(providers.Free(known.Connection, func(name string) bool {
		return g.provider(name) != nil || g.app.providerNameFree(name) != nil
	}), known.Name)
	c.App, c.Fields = known.Needs(), known.Fields()
	return c
}

func newChoice(name, help string) BackendChoice {
	return BackendChoice{Name: name, Help: help + " (adds it as a provider)", New: true}
}

func (n *providerNode) choice() BackendChoice {
	p := n.listed()
	c := BackendChoice{Name: n.name, App: p.App, Help: settings.BackendHelp[p.Kind]}
	if p.Kind == settings.ModelAPI {
		c.Help = api.Named(p.To())
	}
	if !p.Enabled {
		c.Help += " (disabled)"
	}
	return c
}

func (g *graph) toChooseFrom(st settings.State) settings.State {
	st.Type, st.Enum, st.EnumHelp = settings.TypeEnum, nil, map[string]string{}
	for _, c := range g.backendChoices().Each {
		if !c.New || c.App == "" {
			st.Enum, st.EnumHelp[c.Name] = append(st.Enum, c.Name), c.Help
		}
	}
	return st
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
	each := a.graph.backendChoices().Each
	i := slices.IndexFunc(each, func(c BackendChoice) bool { return c.Name == strings.TrimSpace(name) })
	if i < 0 || !each[i].New {
		return nil
	}
	return a.writesProvider(ctx, each[i].Name, false, func(dir string) error { return providers.Write(dir, each[i].Name, each[i].Fields) })
}
