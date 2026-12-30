package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type attachment struct {
	settings.LLMProvider
	why *problem.Problem
}

func (g *graph) firstUsable(of string, list settings.LLMProviders) attachment {
	for _, p := range list {
		if n := g.provider(p.Name); n != nil && n.present() && n.enabled() {
			return attachment{LLMProvider: p}
		}
	}
	return attachment{why: g.noneUsable(of, list)}
}

func (g *graph) noneUsable(of string, list settings.LLMProviders) *problem.Problem {
	if len(list) == 0 {
		return &problem.Problem{What: said.T("it lists no provider"), Fix: said.T("say which it can run on: `", listsProviders(of), "`"), Severity: problem.Error}
	}
	fix := addsProvider(list[0].Name)
	if i := slices.IndexFunc(list, func(p settings.LLMProvider) bool { return g.provider(p.Name) != nil }); i >= 0 {
		fix = said.Cmd("providers", "enable", list[i].Name)
	}
	return &problem.Problem{What: said.T("none of its providers is set up and enabled"), Fix: said.T("`", fix, "`, or list another: `", listsProviders(of), "`"), Severity: problem.Error}
}

func listsProviders(of string) said.Part {
	return said.Cmd("settings", "set", automations.Key(of, settings.LLMProvidersField), "<providers>")
}
