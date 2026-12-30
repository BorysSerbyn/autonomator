package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) offerOf(p settings.LLMProvider) (is providerOffer, on llm.Backend, err error) {
	if _, err := a.settingsRead(); err != nil {
		return is, nil, err
	}
	n := a.graph.provider(p.Name)
	why := &problem.Problem{What: said.T("isn't set up"), Fix: said.T(addsProvider(p.Name))}
	if n != nil {
		def := n.definition.Load()
		switch {
		case def == nil:
			why = n.notLoading(false)
		case !n.enabled():
			why = &problem.Problem{What: said.T("is disabled"), Fix: said.T(said.Cmd("providers", "enable", p.Name))}
		default:
			return n.offering(def, n.served.Load()), backendOver(p.Name, withModel(def.API, p.Model), n.env()), nil
		}
	}
	why.What = said.T("the provider "+p.Name+" ", why.What)
	return is, nil, why.Err()
}

var noneSetUp = problem.Problem{
	What: said.T("No provider is set up"),
	Fix: said.T("add one that prompts can run on: `", addsProvider("claude-code"), "`, `", addsProvider("codex"), "`, `",
		addsProvider("anthropic"), "` or `", addsProvider("ollama"), "`"),
}

func (a *App) runsNoPrompts() error {
	if is, _ := a.settingsRead(); is.Bool(settings.NeedsProvider) {
		return nil
	}
	fix := noneSetUp.Fix
	for n := range a.graph.providersSetUp() {
		switch {
		case !n.present():
		case n.enabled():
			return nil
		default:
			fix = said.T("`", said.Cmd("providers", "enable", n.name), "`")
		}
	}
	return problem.Problem{What: said.T("this machine runs no prompts: no provider is enabled, and it's set to need none (" + settings.NeedsProvider + ")"), Fix: fix}.Err()
}

func (n *configFile) heedsWhatsSetUp(_ context.Context, a *App, _ tryAgain) (ownChange[*configFile], error) {
	why := a.nothingToRunOn()
	if sameValue(n.noProvider.Load(), why) {
		return nil, nil
	}
	return func(n *configFile) error {
		n.noProvider.Store(why)
		return nil
	}, nil
}

func (a *App) nothingToRunOn() *problem.Problem {
	if is, _ := a.settingsRead(); !is.Bool(settings.NeedsProvider) || anyOf(a.graph.providersSetUp(), (*providerNode).present) {
		return nil
	}
	return &noneSetUp
}
