package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type ProviderChoice struct {
	Name, Help string
	App        string
	New        bool
	Fields     map[string]string
}

type providerChoicesAsked struct{}

func (*providerChoicesAsked) answer(_ context.Context, g *graph) (any, error) {
	return g.providerChoices(), nil
}

func (c *Client) ProviderChoices() ([]ProviderChoice, error) {
	return answered[[]ProviderChoice](c, &providerChoicesAsked{})
}

type apiChoiceAsked struct{ URL string }

func (q *apiChoiceAsked) answer(_ context.Context, g *graph) (any, error) {
	if err := (api.OpenAICompat{BaseURL: q.URL}).CheckURL(); err != nil {
		return nil, err
	}
	return g.apiChoice(api.KnownAPI{URL: q.URL, Connection: providers.NameFor(q.URL)}), nil
}

func (c *Client) APIChoice(url string) (ProviderChoice, error) {
	return answered[ProviderChoice](c, &apiChoiceAsked{url})
}

func (g *graph) providerChoices() (each []ProviderChoice) {
	for _, kind := range settings.BackendKinds() {
		if kind == settings.ModelAPI {
			each = append(each, g.apiChoices()...)
		} else if n := g.provider(kind); n != nil {
			each = append(each, n.choice())
		} else if g.app.providerNameFree(kind) == nil {
			each = append(each, newChoice(kind, settings.BackendHelp[kind]))
		}
	}
	return each
}

func (g *graph) apiChoices() (each []ProviderChoice) {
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

func (g *graph) apiChoice(known api.KnownAPI) ProviderChoice {
	for n := range g.providersSetUp() {
		if def := n.definition.Load(); def != nil && known.Is(def.API) {
			return n.choice()
		}
	}
	c := newChoice(g.freeName(known.Connection), known.Name)
	c.App, c.Fields = known.Needs(), known.Fields()
	return c
}

func newChoice(name, help string) ProviderChoice {
	return ProviderChoice{Name: name, Help: help + " (adds it as a provider)", New: true}
}

func (n *providerNode) choice() ProviderChoice {
	kind, to := settings.BackendKind(n.name), api.Connection{}
	if def := n.definition.Load(); def != nil {
		to = def.API
	}
	c := ProviderChoice{Name: n.name, App: to.App, Help: settings.BackendHelp[kind]}
	if kind == settings.ModelAPI {
		c.Help = api.Named(to)
	}
	if !n.enabled() {
		c.Help += " (disabled)"
	}
	return c
}
