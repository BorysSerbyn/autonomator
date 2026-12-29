package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (a *App) Backend() (llm.Backend, error) {
	vals, err := a.settingsRead()
	if err != nil {
		return nil, err
	}
	return a.backendNamed(vals.String(settings.BackendSetting)), nil
}

func (a *App) backendNamed(name string) llm.Backend {
	if a.needsNoProvider() {
		return llm.NewNone()
	}
	to, why := a.connectionOf(name)
	if why != nil {
		return llm.NotSetUp(name, *why)
	}
	return backendOver(name, to, a.LLMEnv())
}

func (a *App) needsNoProvider() bool {
	return !a.Settings().Bool(settings.NeedsProvider) && !a.providerEnabled()
}

func (a *App) providerEnabled() bool {
	return anyOf(a.graph.providersSetUp(), func(n *providerNode) bool { return n.paused.Load() == nil })
}

func (a *App) NoModel() *problem.Problem {
	if b, err := a.Backend(); err == nil && b.Name() == llm.NoBackend {
		return problemOf(&llm.NoModel)
	}
	return nil
}

func problemOf(p *llm.Problem) *problem.Problem {
	if p == nil {
		return nil
	}
	return &problem.Problem{What: p.Text, Fix: p.Fix, Severity: problem.Error}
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

func (a *App) nothingToRunOn() *llm.Problem {
	enabled, _ := a.settingsRead()
	switch {
	case !enabled.Bool(settings.NeedsProvider):
		return nil
	case !anyOf(a.graph.providersSetUp(), (*providerNode).present):
		return &llm.NoneSetUp
	case enabled.String(settings.BackendSetting) == "":
		return &llm.NotChosen
	}
	return nil
}
