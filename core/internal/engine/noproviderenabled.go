package engine

import (
	"slices"
	"strconv"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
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

const setUpButton = "Set Up…"

type lacking []LacksAProvider

type mayLackAProvider interface{ whatItLacks() *LacksAProvider }

func lackingIn(offered []any) (each lacking) {
	for _, o := range offered {
		if is, may := o.(mayLackAProvider); may && is.whatItLacks() != nil {
			each = append(each, *is.whatItLacks())
		}
	}
	return each
}

func (g *graph) lackingAProvider() lacking {
	is, err := outputNow(g, g.theApp().status)
	if err != nil || is == nil {
		return nil
	}
	return lackingIn(statustree.Offered(is.Below))
}

func (each lacking) names() (names []string) {
	for _, l := range each {
		names = append(names, l.Name)
	}
	return names
}

func (each lacking) allAccept() []string {
	return slices.DeleteFunc(slices.Clone(each[0].Accepts), func(name string) bool {
		return slices.ContainsFunc(each, func(l LacksAProvider) bool { return !slices.Contains(l.Accepts, name) })
	})
}

func canBeHad(name string) bool { return api.NotHere(name) == "" }

func (each lacking) canHaveOne() bool {
	return slices.ContainsFunc(each, func(l LacksAProvider) bool { return slices.ContainsFunc(l.Accepts, canBeHad) })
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
	return whatsMissing(setUp, lackingIn(offered))
}

func whatsMissing(setUp []offeredProvider, each lacking) (out []problem.Problem) {
	none := noneEnabled(setUp)
	if none != nil && len(each) == 0 {
		step := problem.Step{Title: none.What.String(), Detail: "Prompts need one to run."}
		if len(setUp) == 0 {
			step.Button = setUpButton
		}
		return []problem.Problem{setupProblem(none.What, none.Fix, problem.Attention, step)}
	}
	disabled, unfit := each.apart(setUp)
	for _, on := range setUp {
		if waiting := disabled[on.name]; len(waiting) > 0 {
			out = append(out, isDisabled(on.name, waiting))
		}
	}
	if len(unfit) > 0 {
		p := noneFits(unfit)
		if len(setUp) == 0 {
			p.Step.Title, p.Step.Detail = "No provider is set up", words.Listed(unfit.names(), "and")+" can't run without one."
			if !unfit.canHaveOne() {
				p.Fix = none.Fix
			}
		}
		out = append(out, p)
	}
	return out
}

func (each lacking) apart(setUp []offeredProvider) (disabled map[string]lacking, unfit lacking) {
	disabled, enabled := map[string]lacking{}, map[string]bool{}
	for _, p := range setUp {
		enabled[p.name] = p.enabled
	}
	for _, l := range each {
		first := slices.IndexFunc(l.Accepts, func(name string) bool { _, is := enabled[name]; return is })
		if first < 0 {
			unfit = append(unfit, l)
		} else if on := l.Accepts[first]; !enabled[on] {
			disabled[on] = append(disabled[on], l)
		}
	}
	return disabled, unfit
}

func isDisabled(provider string, waiting lacking) problem.Problem {
	title, has := ProviderTitle(provider)+" is disabled", words.Listed(waiting.names(), "and")+" have"
	if len(waiting) == 1 {
		has = waiting[0].Name + " has"
	}
	return setupProblem(said.T(title+", and "+has+" no enabled provider to run on"), said.T(said.Cmd("providers", "enable", provider)), problem.Attention,
		problem.Step{Title: title, Detail: has + " no enabled provider to run on.", Button: "Enable"})
}

func noneFits(each lacking) problem.Problem {
	all := each.allAccept()
	fix, can, who := []any{"add one they can all run on: "}, "All of them can run on ", words.Listed(each.names(), "and")
	switch len(each) {
	case 1:
		fix, can = []any{"add one it can run on: "}, "It can run on "
	case 2:
		fix, can = []any{"add one both can run on: "}, "Both can run on "
	}
	detail := can + words.Listed(titlesOf(all), "or") + "."
	if len(all) == 0 {
		fix, detail = []any{"add one that each can run on: "}, "They can't all run on the same one."
		for _, l := range each {
			for _, name := range l.Accepts {
				if !slices.Contains(all, name) {
					all = append(all, name)
				}
			}
		}
	}
	if !each.canHaveOne() {
		detail = "Only " + words.Listed(titlesOf(all), "or") + " does, and this computer can't have it. Another can be listed on an automation's page."
		fix = nil
		for _, l := range each {
			fix = append(fix, "list another for "+l.Name+": `", listsProviders(l.Name), "`; ")
		}
		fix[len(fix)-1] = "`"
	}
	for i, name := range slices.DeleteFunc(all, func(name string) bool { return !canBeHad(name) }) {
		if i > 0 {
			fix = append(fix, " or ")
		}
		adds := addsProvider(name)
		if knownAs(name).Needs() != "" {
			adds = said.Cmd("providers", "install", name)
		}
		fix = append(fix, "`", adds, "`")
	}
	what := said.T("No provider that " + who + " can run on is set up")
	if len(each) > 2 {
		who = each[0].Name + " and " + strconv.Itoa(len(each)-1) + " others"
	}
	return setupProblem(what, said.T(fix...), problem.Attention, problem.Step{Title: "No provider works with " + who, Detail: detail, Button: setUpButton})
}

func titlesOf(providers []string) (titles []string) {
	for _, name := range providers {
		titles = append(titles, ProviderTitle(name))
	}
	return titles
}

func (g *graph) offeredProviders() (setUp []offeredProvider) {
	for n := range g.providersSetUp() {
		setUp = append(setUp, offeredProvider{name: n.name, enabled: n.enabled()})
	}
	return setUp
}

func (a *App) runsNoPrompts() error {
	none := noneEnabled(a.graph.offeredProviders())
	if none == nil || a.Settings().Bool(settings.NeedsProvider) {
		return nil
	}
	return problem.Problem{What: said.T("this machine runs no prompts: no provider is enabled, and it's set to need none (" + settings.NeedsProvider + ")"), Fix: none.Fix}.Err()
}
