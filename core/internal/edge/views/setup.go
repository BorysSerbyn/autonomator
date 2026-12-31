package views

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Setup(left engine.ToSetUp) SetupOutput {
	out := SetupOutput{Problems: []SetupStep{}, Open: landing(left.Landing)}
	for _, p := range left.Problems {
		out.Problems = append(out.Problems, setupStep(p))
	}
	if len(left.Problems) > 0 {
		out.Open, out.Badge = runstatus.Target{Action: "show-setup"}, fmt.Sprintf("%d to do", len(left.Problems))
	}
	return out
}

func setupStep(p engine.SetupProblem) SetupStep {
	is := SetupStep{SetupProblem: problemSaid(p), Title: cmp.Or(p.Step.Title, words.Capitalize(p.Text)), Detail: p.Step.Detail}
	if i := slices.IndexFunc(is.Actions, func(a Action) bool { return a.Setting == "" }); i >= 0 {
		is.Button = new(is.Actions[i])
		is.Button.Label = cmp.Or(p.Step.Button, is.Button.Label)
	}
	return is
}

func problemSaid(p engine.SetupProblem) SetupProblem {
	return SetupProblem{Reason: p.Reason, Actions: fixActions(p.FixSaid)}
}

func problemsSaid(problems []engine.SetupProblem) (out []SetupProblem) {
	for _, p := range problems {
		out = append(out, problemSaid(p))
	}
	return out
}

func landing(page string) runstatus.Target {
	if page == "" {
		return runstatus.Target{Action: "show-app"}
	}
	return runstatus.Target{Action: "show-page", Page: page}
}

var fixVerbs = map[string]string{
	"auth login": "sign-in", "permissions request": "allow", "settings set": "set", "mcp connect": "connect",
	"usage statusline": "install", "templates install": "install", "apps open": "open", "providers enable": "enable", "providers check": "check", "providers add": "add", "providers install": "add",
}

func fixActions(fix said.Text) []Action {
	out := []Action{}
	for _, p := range fix.Parts {
		if p.Command == nil || len(p.Command.Args) == 0 {
			continue
		}
		args := append([]string{Tree(p.Command.Of)}, p.Command.Args...)
		name := fixVerbs[args[0]+" "+args[1]]
		if args[1] == "trust" {
			name = "trust"
		}
		if name == "" {
			continue
		}
		a := Action{Name: name, Label: actionLabels[name], Command: placed(args)}
		switch name {
		case "trust":
			a.Review, a.Command = true, append(a.Command, "--yes")
		case "set":
			a.Setting, a.Label = args[2], ""
		case "add":
			a.Label = "Add " + engine.ProviderTitle(args[2])
			if args[1] == "install" {
				a.Command = append(a.Command, "--yes")
			}
		case "enable":
			a.Label += " " + engine.ProviderTitle(args[2])
		}
		out = append(out, a)
	}
	return out
}

func placed(args []string) []string {
	out := []string{}
	for _, a := range args {
		if !strings.HasPrefix(a, "<") {
			out = append(out, a)
		}
	}
	return out
}
