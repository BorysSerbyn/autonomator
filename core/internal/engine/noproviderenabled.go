package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func noneEnabled(setUp []offeredProvider) *problem.Problem {
	enables := []any{"enable one: "}
	for _, p := range setUp {
		if p.enabled {
			return nil
		}
		if len(enables) > 1 {
			enables = append(enables, " or ")
		}
		enables = append(enables, "`", said.Cmd("providers", "enable", p.name), "`")
	}
	if len(enables) > 1 {
		return &problem.Problem{What: said.T("No provider is enabled"), Fix: said.T(enables...)}
	}
	return &problem.Problem{What: said.T("No provider is set up"), Fix: said.T("add one that prompts can run on: `", addsProvider("claude-code"), "`, `",
		addsProvider("codex"), "`, `", addsProvider(api.Anthropic), "` or `", addsProvider(api.Ollama), "`")}
}

type appAndItsProviders struct{ setUp int }

func (a appAndItsProviders) Combined(offered []any) []problem.Problem {
	var needsOne bool
	var setUp []offeredProvider
	for _, o := range offered {
		switch is := o.(type) {
		case configOffer:
			needsOne = is.needsProvider
		case offeredProvider:
			setUp = append(setUp, is)
		}
	}
	if !needsOne || len(setUp) < a.setUp {
		return nil
	}
	if none := noneEnabled(setUp); none != nil {
		return []problem.Problem{setupProblem(none.What, none.Fix, problem.Attention)}
	}
	return nil
}

func (a *App) runsNoPrompts() error {
	var setUp []offeredProvider
	for n := range a.graph.providersSetUp() {
		setUp = append(setUp, offeredProvider{name: n.name, enabled: n.enabled()})
	}
	none := noneEnabled(setUp)
	if none == nil || a.Settings().Bool(settings.NeedsProvider) {
		return nil
	}
	return problem.Problem{What: said.T("this machine runs no prompts: no provider is enabled, and it's set to need none (" + settings.NeedsProvider + ")"), Fix: none.Fix}.Err()
}
