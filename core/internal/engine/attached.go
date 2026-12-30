package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (x *automationDefinition) providers() settings.LLMProviders {
	if x != nil && x.Config.LLM != nil {
		return x.Config.LLM.Providers
	}
	return nil
}

func (n *automation) modelsOn(provider string) (names []string) {
	for _, p := range n.shown().providers() {
		if p.Name == provider {
			names = append(names, p.Model)
		}
	}
	return names
}

func (n *automation) attached() attachment {
	return attachedTo(n.name, n.shown().providers(), n.g.providerAsSetUp)
}

func (n *automation) provider() *providerNode {
	if is, there := firstUsable(n.shown().providers(), n.g.providerAsSetUp); there {
		return n.g.provider(is.Name)
	}
	return nil
}

func (n *automation) providerWorks(ctx context.Context, def *automationDefinition) error {
	on := n.provider()
	if def.Prompt == nil || on == nil || on.broken() == nil && on.knowsItHas(n.attached().Model) {
		return nil
	}
	_ = n.g.run(ctx, on.asker)
	if err := ctx.Err(); err != nil {
		return err
	}
	if p := on.broken(); p != nil {
		return unmetError{*p, on}
	}
	_, _, err := n.runsOn()
	return err
}

func (g *graph) asksTheirProviders(ctx context.Context, automations []string) {
	var asks []Hook
	for _, name := range automations {
		if n := g.automation(name); n != nil && n.provider() != nil && !slices.Contains(asks, Hook(n.provider().asker)) {
			asks = append(asks, n.provider().asker)
		}
	}
	_ = g.run(ctx, asks...)
}

func (n *automation) runsOn() (llm.Backend, settings.LLMProvider, error) {
	is := n.attached()
	if is.why != nil {
		return nil, is.LLMProvider, is.why.Err()
	}
	offer, b, err := n.g.app.offerOf(is.LLMProvider)
	if err != nil {
		return nil, is.LLMProvider, err
	}
	is.Model, err = offer.exactly(is.Model)
	return b, is.LLMProvider, err
}

func (is attachment) problem(of string) []problem.Problem {
	if is.why == nil {
		return nil
	}
	why := *is.why
	why.What = said.T(of+": ", why.What)
	return []problem.Problem{why}
}

func (n *automation) overLimit() string {
	if on := n.provider(); on != nil {
		if read := on.usage.Load(); read != nil && read.Value.Over {
			return read.Value.Reason
		}
	}
	return ""
}
