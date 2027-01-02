package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (g *graph) firstUsable(list settings.LLMProviders) *providerNode {
	for _, p := range list {
		if n := g.provider(p.Name); n != nil && n.present() && n.enabled() {
			return n
		}
	}
	return nil
}

type attachment struct {
	settings.LLMProvider
	backend llm.Backend
}

type itsProvider struct {
	provider string
	none     *problem.Problem
}

func itsProviderAmong(lines looper.Lines) (is itsProvider) {
	for _, l := range lines {
		if to, there := l.To.(*providerNode); there {
			is.provider = to.name
		}
	}
	return is
}

func (n *providerNode) loaded() (*providerDefinition, error) {
	if def := n.definition.Load(); def != nil {
		return def, nil
	}
	why := n.notLoading(false)
	why.What = said.T("the provider "+n.name+" ", why.What)
	return nil, why.Err()
}

func (n *providerNode) runs(p settings.LLMProvider) (attachment, error) {
	def, err := n.loaded()
	if err != nil {
		return attachment{}, err
	}
	is := attachment{p, registry.Of(n.name, withModel(def.API, p.Model), n.env())}
	is.Model, err = n.offering(def, n.served.Load()).exactly(p.Model)
	return is, err
}
