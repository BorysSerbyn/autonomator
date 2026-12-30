package views

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type LLMProvidersView struct {
	About    string             `json:"about" desc:"About says how the list works, and whose it is (\"It runs on the first one that's set up and enabled. This is your own list, in place of the author's.\")."`
	Setting  string             `json:"setting" desc:"Setting is the key that changes it: \"settings set\" takes the whole list as each row's Text, joined by commas, and \"settings reset\" brings back the file's."`
	Own      bool               `json:"own" desc:"Own is true while the list is mine, not its file's."`
	InFile   bool               `json:"inFile" desc:"InFile is whether its file has a list. CanReset is whether there's one to go back to: the list is my own, and its file has one."`
	CanReset bool               `json:"canReset"`
	Problems []SetupProblem     `json:"problems,omitempty" desc:"Problems are what keeps it from running on any of them: it lists none, none is set up and enabled, or the one it runs on can't do something it asks for. Each has its fix. A problem of the provider itself is on its row."`
	Blocks   []SetupProblem     `json:"blocks,omitempty" desc:"Blocks are the problems of its providers that keep it from running now, its own and those of the one it runs on, for a banner that says it won't run to offer their fixes."`
	List     []LLMProviderRow   `json:"list" desc:"List are the providers it can run on, in order of preference."`
	Others   []OtherLLMProvider `json:"others" desc:"Others are those set up that aren't on the list, to add to it, by title."`
}

type LLMProviderRow struct {
	Name         string           `json:"name"`
	Title        string           `json:"title"`
	Text         string           `json:"text" desc:"Text is the row as the setting takes it (\"claude-code model=opus effort=high\")."`
	Model        string           `json:"model,omitempty" desc:"Model and Effort are what the list says, absent for the provider's own defaults. DefaultModel is that default, where it's known. Uses says both in words (\"opus · high\", \"default model\")."`
	Exactly      string           `json:"exactly,omitempty" desc:"Exactly is the model a family's name (\"haiku\") stands for now, where the provider says it: the newest it has."`
	Effort       string           `json:"effort,omitempty"`
	DefaultModel string           `json:"defaultModel,omitempty"`
	Uses         string           `json:"uses"`
	Efforts      []string         `json:"efforts" desc:"Efforts are the ones it takes, to choose from; none, when it takes none. The models to offer are in \"providers list\"."`
	RunsOn       bool             `json:"runsOn" desc:"RunsOn is true for the one it runs on now: the first that's set up and enabled. RunsOnText says so."`
	RunsOnText   string           `json:"runsOnText,omitempty"`
	Skipped      string           `json:"skipped,omitempty" desc:"Skipped says why it's passed over: \"Not set up\" or \"Disabled\"."`
	Health       runstatus.Health `json:"health" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health is the colour of the one it runs on; none for the others."`
	Problems     []SetupProblem   `json:"problems,omitempty" desc:"Problems are the provider's own, for the one it runs on."`
	CantDo       []SetupProblem   `json:"cantDo,omitempty" desc:"CantDo is what this one can't do that's asked of it (an effort or a model it doesn't have, a folder, a session, built-in tools). It keeps it from running only on the one it runs on."`
}

type OtherLLMProvider struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	State string `json:"state,omitempty" desc:"State is \"Disabled\" while it is: it can be listed, and is passed over."`
}

func llmProviders(of string, f *engine.PromptProviders) *LLMProvidersView {
	if f == nil {
		return nil
	}
	v := &LLMProvidersView{About: "It runs on the first one that's set up and enabled.", Setting: automations.Key(of, settings.LLMProvidersField), Own: f.Own, InFile: f.InFile, CanReset: f.Own && f.InFile,
		Problems: problemsShown(f.Wrong, f.Each), List: []LLMProviderRow{}, Others: []OtherLLMProvider{}}
	switch {
	case v.CanReset:
		v.About += " This is your own list, in place of the author's."
	case f.Own:
		v.About += " This is your own list."
	}
	for _, p := range f.Each {
		row := llmProviderRow(p)
		v.List = append(v.List, row)
		for _, its := range row.Problems {
			if its.Health == runstatus.HealthError {
				v.Blocks = append(v.Blocks, its)
			}
		}
	}
	v.Blocks = append(v.Blocks, v.Problems...)
	for _, o := range f.Others {
		other := OtherLLMProvider{Name: o.Name, Title: o.Title}
		if o.Disabled {
			other.State = isDisabled
		}
		v.Others = append(v.Others, other)
	}
	return v
}

const isDisabled = "Disabled"

func llmProviderRow(p engine.PromptProvider) LLMProviderRow {
	r := LLMProviderRow{Name: p.Name, Title: p.Title, Text: settings.LLMProvider{Name: p.Name, Model: p.Model, Effort: p.Effort}.String(),
		Model: p.Model, Exactly: p.Exactly, Effort: p.Effort, DefaultModel: p.DefaultModel, Uses: "default model", Efforts: p.Efforts, RunsOn: p.RunsOn, Health: p.Health,
		Problems: problemsShown(p.Problems, []engine.PromptProvider{p}), CantDo: problemsShown(p.CantDo, []engine.PromptProvider{p})}
	if p.Model != "" {
		r.Uses = p.Model
	}
	if p.Effort != "" {
		r.Uses += " · " + p.Effort
	}
	switch {
	case p.RunsOn:
		r.RunsOnText = "Runs on this"
	case p.NotSetUp:
		r.Skipped = "Not set up"
	case p.Disabled:
		r.Skipped = isDisabled
	}
	return r
}

func problemsShown(problems []engine.SetupProblem, on []engine.PromptProvider) []SetupProblem {
	out := problemsSaid(problems)
	for i, p := range out {
		if !slices.ContainsFunc(on, func(of engine.PromptProvider) bool { return strings.HasPrefix(p.Text, of.Title+" ") }) {
			out[i].Text = words.Capitalize(p.Text)
		}
	}
	return out
}

func modelText(f *engine.PromptProviders) (text string, byDefault bool) {
	if f != nil {
		for _, p := range f.Each {
			if p.RunsOn {
				return llmProviderRow(p).Uses + ", on " + p.Title, p.Model == ""
			}
		}
	}
	return "No provider this " + edge.Noun + " can run on", true
}
