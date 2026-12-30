package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (x *automationDefinition) providers() settings.LLMProviders {
	if x != nil && x.Config.LLM != nil {
		return x.Config.LLM.Providers
	}
	return nil
}

func (n *automation) modelOn(provider string) string {
	p, _ := n.shown().providers().Named(provider)
	return p.Model
}

func (n *automation) provider() *providerNode { return lineTo[*providerNode](n) }

func (n *automation) runsOn() (attachment, error) {
	def, on := n.shown(), n.provider()
	switch {
	case def == nil:
		return attachment{}, errNotInstalled(n.name)
	case on == nil:
		return attachment{}, withoutAProvider(def).Err()
	}
	listed, _ := def.providers().Named(on.name)
	return on.runs(listed)
}

func (n *automation) runsOnOnceAsked(ctx context.Context) (attachment, error) {
	on := n.provider()
	if on == nil || stopping(on) == nil && on.knowsItHas(n.modelOn(on.name)) {
		return n.runsOn()
	}
	_ = n.g.run(ctx, on.asker)
	if err := ctx.Err(); err != nil {
		return attachment{}, err
	}
	if p := stopping(on); p != nil {
		return attachment{}, unmetError{*p, on}
	}
	return n.runsOn()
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

func withoutAProvider(def *automationDefinition) *problem.Problem {
	of, gives := def.Name(), def.Prompt.Unlisted
	switch {
	case len(def.providers()) > 0:
	case gives != settings.LLMProvider{}:
		gives.Name = "<provider>"
		return &problem.Problem{What: said.T("it lists no provider, and the model and effort in its file do nothing unless they're a provider's on its list"), Severity: problem.Error,
			Fix: said.T("give them to the one it can run on: `", said.Cmd("settings", "set", automations.Key(of, settings.LLMProvidersField), gives.String()), "`")}
	default:
		return &problem.Problem{What: said.T("it lists no provider"), Fix: said.T("say which it can run on: `", listsProviders(of), "`"), Severity: problem.Error}
	}
	return &problem.Problem{What: said.T("none of its providers is set up and enabled"), Severity: problem.Error,
		Fix: said.T("enable or add one (`", said.Cmd(Hooks.Name(), "show", of), "` says how), or list another: `", listsProviders(of), "`")}
}

func listsProviders(of string) said.Part {
	return said.Cmd("settings", "set", automations.Key(of, settings.LLMProvidersField), "<providers>")
}

func (n *automation) overLimit() string {
	if on := n.provider(); on != nil {
		if read := on.usage.Load(); read != nil && read.Value.Over {
			return read.Value.Reason
		}
	}
	return ""
}
