package engine

import (
	"cmp"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (o providerOffer) cantDo(of string, p settings.LLMProvider, wants *LLMConfig) (out []problem.Problem) {
	is, relists := o.running(p.Model), listsProviders(of)
	cant := func(what, fix said.Text) {
		out = append(out, problem.Problem{What: what, Fix: fix, Severity: problem.Error})
	}
	if err := llm.CheckEffort(o.title, is, p.Effort); err != nil {
		cant(said.TextOf(err), said.T("give it another on the list, or none: `", relists, "`"))
	}
	if asks := wants.asksAnAgent(); len(asks) > 0 && !is.IsAnAgent() {
		cant(said.T(o.title+" can't "+strings.Join(asks, ", ")+": only "+strings.Join(agents(), " and ")+" do"), said.T("put one of them before it on the list: `", relists, "`"))
	} else if err := is.CheckBuiltins(wants.BuiltinTools); err != nil {
		cant(said.T("on "+o.title+", "+err.Error()), said.T("`", said.Cmd("settings", "set", automations.Key(of, "builtinTools"), "<tools>"), "`, or list another provider: `", relists, "`"))
	}
	_, err := is.RunsOn(p.Model)
	_, unserved := o.exactly(p.Model)
	ofItsOwn := said.Cmd("settings", "set", settings.OfProvider(o.name, api.ModelField), "<model>")
	switch {
	case err != nil && p.Model != "":
		cant(said.TextOf(err), said.T("give it another model on the list: `", relists, "`"))
	case err != nil && o.notAdded:
	case err != nil:
		cant(said.TextOf(err), said.T("give it one on the list: `", relists, "`, or choose its default: `", ofItsOwn, "`"))
	case unserved != nil:
		choose, get := relists, ""
		if p.Model == "" {
			choose = ofItsOwn
		}
		if gets := api.GetsAModel(o.to); gets != "" {
			get = " (`" + gets + " " + cmp.Or(p.Model, o.to.Model) + "`)"
		}
		cant(said.TextOf(unserved), said.T("choose one it has: `", choose, "`, or once it has it"+get+", `", said.Cmd("providers", "check", o.name), "`"))
		out[len(out)-1].JudgedAtTheTurn = true
	}
	return out
}

func agents() (titles []string) {
	for _, b := range registry.All(llm.Env{}) {
		if b.Able().IsAnAgent() {
			titles = append(titles, b.Info().Title)
		}
	}
	return titles
}

func (c *LLMConfig) asksAnAgent() (what []string) {
	if c.Folder != "" {
		what = append(what, "work in a folder")
	}
	if c.SaveSession {
		what = append(what, "keep a session")
	}
	if len(c.BuiltinTools) > 0 {
		what = append(what, "use built-in tools")
	}
	return what
}

func cantRunOn(d automations.Definition, c RunConfig, offered []any) (out []problem.Problem) {
	for _, offer := range offered {
		is, ok := offer.(offeredProvider)
		if !ok || is.runs == nil {
			continue
		}
		o := *is.runs
		for _, p := range c.LLM.Providers {
			if p.Name != o.name {
				continue
			}
			out = o.cantDo(d.Name(), p, c.LLM)
			if len(d.Prompt.Outcome.NothingToDo) > 0 && !d.Prompt.Output && !llm.AsksOutcome(o.running(p.Model)) {
				out = append(out, problem.Problem{Severity: problem.Attention,
					What: said.T("its model's context is too small to ask it how a run went, so a run with nothing to do is recorded as done; an output schema can say it")})
			}
		}
	}
	for i, p := range out {
		out[i].What = said.T(d.Name()+": ", p.What)
	}
	return out
}
