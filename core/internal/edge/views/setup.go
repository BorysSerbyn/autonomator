package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

func Setup(f engine.SetupFacts) SetupOutput {
	out := SetupOutput{Steps: make([]SetupStep, len(f.Steps)), Groups: []SetupGroup{}, Done: f.Done, Remaining: f.Remaining}
	for i, sf := range f.Steps {
		st := Step(sf)
		g := setupGroups[sf.Step]
		st.Group = g
		out.Steps[i] = st
		if len(out.Groups) == 0 || out.Groups[len(out.Groups)-1].Title != g {
			out.Groups = append(out.Groups, SetupGroup{Title: g, Single: singleSetupGroups[sf.Step]})
		}
		group := &out.Groups[len(out.Groups)-1]
		group.steps++
		if st.Done {
			group.done++
		}
		group.Progress = setupProgress(sf.Step, group.done, group.steps)
	}
	return out
}

func Step(f engine.SetupStepFacts) SetupStep {
	st := setupStep(f)
	wordStep(&st, f)
	for i, a := range st.Actions {
		ac := &st.Actions[i]
		switch {
		case st.Step == engine.StepBackend && a.Name == "sign-in":
			ac.Label = "Enter API Key…"
		case st.Step == engine.StepUsage && a.Name == "install":
			ac.Label = "Set Up"
		case st.Step == engine.StepFix && a.Name == "show":
			ac.Label = "Open " + st.Subject + "…"
		case st.Step == engine.StepSignIn && a.Name == "sign-in":
			ac.Label = "Sign In…"
		case st.Step == engine.StepApp && a.Name == "trust" && a.Review:
			ac.Confirm = &Confirm{Title: "Trust"}
		case st.Step == engine.StepApp && a.Name == "open":
			ac.Help = openHelp
		}
	}
	if st.Step == engine.StepFix {
		st.Step = edge.ClockNoun
	}
	return st
}
