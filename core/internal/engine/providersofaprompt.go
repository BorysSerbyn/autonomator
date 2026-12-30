package engine

import (
	"cmp"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (d *automationDefinition) itsProviders(on itsProvider, all []listable) *PromptProviders {
	written, _ := d.Values[settings.LLMProvidersField].(settings.LLMProviders)
	is := &PromptProviders{Own: d.Config.LLM.OwnProviders, InFile: len(written) > 0, Each: []PromptProvider{}, Others: []OtherProvider{}}
	if is.Own {
		is.UnusedModel, is.UnusedEffort = d.Prompt.Unlisted.Model, d.Prompt.Unlisted.Effort
	}
	listed := map[string]bool{}
	for _, p := range d.providers() {
		row := PromptProvider{Name: p.Name, Model: p.Model, Effort: p.Effort, Health: runstatus.HealthNone}
		i := slices.IndexFunc(all, func(x listable) bool { return x.name == p.Name })
		var x listable
		if row.NotSetUp = i < 0; row.NotSetUp {
			x.providerOffer = notSetUp(p.Name)
		} else {
			x = all[i]
		}
		row.Title, row.Efforts, row.Disabled = x.title, append([]string{}, x.running(p.Model).Efforts()...), !row.NotSetUp && !x.enabled
		switch {
		case row.NotSetUp:
			row.Use = said.T(addsProvider(p.Name))
		case row.Disabled:
			row.Use = said.T(said.Cmd("providers", "enable", p.Name))
		}
		row.DefaultModel = x.to.Model
		if id, _ := x.exactly(p.Model); id != cmp.Or(p.Model, x.to.Model) {
			row.Exactly = id
		}
		cant := x.cantDo(d.Name(), p, d.Config.LLM, d.Prompt.Fixed)
		row.CantDo = setupProblems(cant)
		if row.RunsOn = on.provider == p.Name; row.RunsOn {
			row.Health, row.Problems = x.health, x.problems
			if len(cant) > 0 {
				row.Health = runstatus.HealthError
			}
			is.Wrong = append(is.Wrong, row.CantDo...)
		}
		listed[p.Name] = true
		is.Each = append(is.Each, row)
	}
	for _, x := range all {
		if !listed[x.name] {
			is.Others = append(is.Others, OtherProvider{x.name, x.title, !x.enabled})
		}
	}
	if on.none != nil {
		none := *on.none
		if len(is.Each) > 0 {
			none.Fix = said.T("`", is.easiestToUse(), "`, or list another: `", listsProviders(d.Name()), "`")
		}
		is.Wrong = setupProblems([]problem.Problem{none})
	}
	return is
}

func (is *PromptProviders) easiestToUse() said.Text {
	if i := slices.IndexFunc(is.Each, func(p PromptProvider) bool { return p.Disabled }); i >= 0 {
		return is.Each[i].Use
	}
	return is.Each[0].Use
}

func (is *PromptProviders) KeepItFromRunning() []SetupProblem {
	var out []SetupProblem
	for _, p := range is.Each {
		if p.RunsOn {
			out = append(out, slices.DeleteFunc(slices.Clone(p.Problems), func(p SetupProblem) bool { return p.Health != runstatus.HealthError })...)
		}
	}
	return append(out, is.Wrong...)
}
