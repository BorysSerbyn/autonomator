package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type attachment struct {
	provider string
	why      *llm.Problem
}

func (a *App) mayRunPrompts() []string {
	if name := a.Settings().String(settings.BackendSetting); name != "" {
		return []string{name}
	}
	return nil
}

func (a *App) attachmentNow() attachment {
	if a.needsNoProvider() {
		return attachment{why: &llm.NoModel}
	}
	is := attachment{why: &llm.NotChosen}
	for _, name := range a.mayRunPrompts() {
		if is.why = a.notUsable(name); is.why == nil {
			return attachment{provider: name}
		}
	}
	return is
}

func (a *App) notUsable(name string) *llm.Problem {
	n := a.graph.provider(name)
	switch {
	case n == nil || !n.present():
		return &llm.Problem{Text: said.T("the provider " + name + " isn't set up"), Fix: Providers.installFix(name)}
	case !n.enabled():
		return &llm.Problem{Text: said.T("the provider " + name + " is disabled"), Fix: said.T(said.Cmd("providers", "enable", name))}
	}
	return nil
}
