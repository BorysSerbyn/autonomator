package engine

import (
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

func (g *graph) whatsSetUp() (all []providerSetUp) {
	for n := range g.providersSetUp() {
		if n.present() {
			all = append(all, providerSetUp{n.name, n.enabled()})
		}
	}
	return all
}

func (a *App) runsNoPrompts() error {
	none := noneEnabled(a.graph.whatsSetUp())
	if is, _ := a.settingsRead(); none == nil || is.Bool(settings.NeedsProvider) {
		return nil
	}
	return problem.Problem{What: said.T("this machine runs no prompts: no provider is enabled, and it's set to need none (" + settings.NeedsProvider + ")"), Fix: none.Fix}.Err()
}
