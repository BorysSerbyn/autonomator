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

func (g *graph) providerAsSetUp(name string) (is providerSetUp, there bool) {
	if n := g.provider(name); n != nil && n.present() {
		return providerSetUp{name, n.enabled()}, true
	}
	return is, false
}

func firstUsable(list settings.LLMProviders, setUp setUpAs) (first settings.LLMProvider, there bool) {
	for _, p := range list {
		if is, there := setUp(p.Name); there && is.enabled {
			return p, true
		}
	}
	return first, false
}

func attachedTo(of string, list settings.LLMProviders, setUp setUpAs) attachment {
	if first, there := firstUsable(list, setUp); there {
		return attachment{LLMProvider: first}
	}
	return attachment{why: noneUsable(of, list, setUp)}
}

func noneUsable(of string, list settings.LLMProviders, setUp setUpAs) *problem.Problem {
	if len(list) == 0 {
		return &problem.Problem{What: said.T("it lists no provider"), Fix: said.T("say which it can run on: `", listsProviders(of), "`"), Severity: problem.Error}
	}
	fix := addsProvider(list[0].Name)
	if i := slices.IndexFunc(list, func(p settings.LLMProvider) bool { _, there := setUp(p.Name); return there }); i >= 0 {
		fix = said.Cmd("providers", "enable", list[i].Name)
	}
	return &problem.Problem{What: said.T("none of its providers is set up and enabled"), Fix: said.T("`", fix, "`, or list another: `", listsProviders(of), "`"), Severity: problem.Error}
}

func listsProviders(of string) said.Part {
	return said.Cmd("settings", "set", automations.Key(of, settings.LLMProvidersField), "<providers>")
}
