package views

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func Setup(ps []engine.SetupProblem, shown []product.Page) SetupOutput {
	out := SetupOutput{Problems: append([]SetupProblem{}, problemsSaid(ps)...), Open: landing(shown)}
	if len(ps) > 0 {
		out.Open, out.Badge = runstatus.Target{Action: "show-setup"}, fmt.Sprintf("%d to do", len(ps))
	}
	return out
}

func problemsSaid(problems []engine.SetupProblem) (out []SetupProblem) {
	for _, p := range problems {
		out = append(out, SetupProblem{Reason: p.Reason, Actions: fixActions(p.FixSaid)})
	}
	return out
}

func landing(shown []product.Page) runstatus.Target {
	if slices.ContainsFunc(shown, func(p product.Page) bool { return p.ID == product.Landing }) {
		return runstatus.Target{Action: "show-page", Page: product.Landing}
	}
	return runstatus.Target{Action: "show-app"}
}

var fixVerbs = map[string]string{
	"auth login": "sign-in", "permissions request": "allow", "settings set": "set", "mcp connect": "connect",
	"usage statusline": "install", "templates install": "install", "apps open": "open", "providers enable": "enable", "providers check": "check", "providers add": "add",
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
