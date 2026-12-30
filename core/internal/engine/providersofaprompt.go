package engine

import (
	"cmp"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (d *automationDefinition) itsProviders(on *attachment, all []listable) *PromptProviders {
	written, _ := d.Values[settings.LLMProvidersField].(settings.LLMProviders)
	is := &PromptProviders{Own: d.Config.LLM.OwnProviders, InFile: len(written) > 0, Each: []PromptProvider{}, Others: []OtherProvider{}}
	listed := map[string]bool{}
	for _, p := range d.providers() {
		row := PromptProvider{Name: p.Name, Model: p.Model, Effort: p.Effort, Health: runstatus.HealthNone}
		i := slices.IndexFunc(all, func(x listable) bool { return x.name == p.Name })
		x := listable{providerOffer: notSetUp(p.Name)}
		if row.NotSetUp = i < 0; !row.NotSetUp {
			x = all[i]
		}
		row.Title, row.Efforts, row.Disabled = x.title, append([]string{}, x.running(p.Model).Efforts()...), !row.NotSetUp && !x.enabled
		row.DefaultModel = x.to.Model
		if id, _ := x.exactly(p.Model); id != cmp.Or(p.Model, x.to.Model) {
			row.Exactly = id
		}
		cant := x.cantDo(d.Name(), p, d.Config.LLM)
		row.CantDo = setupProblems(cant)
		if row.RunsOn = on != nil && on.Name == p.Name; row.RunsOn {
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
	if on != nil && on.why != nil {
		is.Wrong = setupProblems([]problem.Problem{*on.why})
	}
	return is
}

func (is *PromptProviders) KeepItFromRunning() []SetupProblem {
	var out []SetupProblem
	for _, p := range is.Each {
		if p.RunsOn {
			out = append(out, slices.DeleteFunc(slices.Clone(p.Problems), func(p SetupProblem) bool { return !p.Blocks })...)
		}
	}
	return append(out, is.Wrong...)
}
