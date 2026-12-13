package views

import (
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func wordStep(st *SetupStep, f engine.SetupStepFacts) {
	lines := actionLines(f.Actions)
	who := strings.Join(f.Who, ", ")
	switch f.Step {
	case engine.StepTemplates:
		templatesWords(st, f)
	case engine.StepBackend:
		backendWords(st, f, lines)
	case engine.StepData:
		st.Status = words.Capitalize(Say(f.Why))
		st.Commands = []string{product.Command + " doctor   # says what's wrong; the next command tries again once it's fixed"}
		if f.State == "left" {
			st.Commands = []string{product.Command + " doctor   # left as it was; the next command tries again once it's fixed"}
		}
	case engine.StepUsage:
		st.Status = "Read from your Claude Code status line (Claude Code's /usage can't be read)"
		if !f.Done {
			st.Status = "Can't be read from Claude Code's /usage: " + Say(f.Why)
		}
		st.Ask = "The app can't read your Claude plan's usage from Claude Code right now. Read it from your Claude Code " +
			"status line instead? Your status line keeps showing what it shows now."
		st.Commands = lines
	case engine.StepMCP:
		st.Status = f.CLI + " has " + product.Command + "'s MCP server: " + f.Lists
		if !f.Why.IsZero() {
			st.Status = words.Capitalize(Say(f.Why))
		}
		st.Commands = lines
	case engine.StepFix:
		st.Status = words.Capitalize(Say(f.Why))
		st.Commands = []string{product.Command + " doctor   # says what's wrong and how to fix it"}
	case engine.StepSignIn:
		st.Status, st.Ask, st.Commands = "Signed in; used by "+who, "Sign in to "+f.Subject+"? "+loginHow(), lines
		if !f.Done {
			st.Status = "Not signed in; used by " + who
		}
	case engine.StepPermission:
		st.Status, st.Commands = Say(f.Why)+"; needed by "+who, lines
		switch {
		case f.Blocks && f.Openable:
			st.Ask = "Ask the OS to allow " + f.Label + " for " + product.Name + "? " + who + " need it."
		case f.Blocks:
			st.Status += "; " + Fix(f.Fix)
		}
	case engine.StepApp:
		appWords(st, f, who, lines)
	case engine.StepTurnOn:
		turnOnWords(st, f, lines)
	}
}

func templatesWords(st *SetupStep, f engine.SetupStepFacts) {
	st.Status = "No " + edge.ClockNouns + " installed yet"
	st.Ask = "First, on its own: which of the templates' projects do you work on (name each one, even if there's " +
		"only one)? Then, each template as its own choice: which should be installed as " + edge.ClockNouns + ", of those of " +
		"your projects and those for any project? Templates with the same name are alternatives. An " + edge.Noun + " on events comes " +
		"with the stream it listens to (with): it's one choice, installed together. None are picked by default."
	st.Commands = []string{
		product.Command + " templates list --json   # each template's project (none: for any project); offer only the ones of the projects they work on, and those with none, and only those with supportsBackend (the others need another llm.backend); an " + edge.Noun + " whose with has a stream is one choice with it, its params theirs together",
		product.Command + " templates install <template> [--set <param>=<value>]...",
	}
	if f.Offered == 0 {
		st.Ask = "There are no templates to install. Write an " + edge.Noun + " of your own instead, or skip this step."
		st.Commands = []string{product.Command + " " + edge.Tree + " create <name> --from <file>   # an " + edge.Noun + " of their own, written with them"}
	}
	if f.Done {
		st.Status = edge.Titles + " installed: " + strings.Join(f.Names, ", ")
	}
}

func backendWords(st *SetupStep, f engine.SetupStepFacts, lines []string) {
	def, _ := settings.Lookup("llm.backend")
	st.Status = Say(f.Why)
	st.Ask = "Which backend should run your " + edge.ClockNouns + "?\n" + strings.Join(engine.ChoiceLines(def, "- ", ": "), "\n")
	st.Commands = append([]string{product.Command + " settings set " + def.Key + " <" + strings.Join(def.Enum, "|") + ">"}, lines...)
	ask, commands, keyNote := api.SetupHints(product.Command, edge.ClockNouns, f.APIURL)
	if f.Backend == api.APIBackend && !f.Done {
		st.Ask += ask
	}
	if st.Commands = append(st.Commands, commands...); f.SignIn == "" {
		st.Commands = append(st.Commands, product.Command+" "+strings.Join(loginArgs(api.APIBackend), " ")+keyNote)
	}
}

func appWords(st *SetupStep, f engine.SetupStepFacts, who string, lines []string) {
	name := f.Subject
	need := " " + who + " need it."
	st.Ask = "Open " + name + "? " + who + " need it running."
	if who == "" {
		need = " It was running before its holds."
		st.Ask = "Open " + name + " again?" + need
	}
	switch f.State {
	case "later":
		st.Status = "Installed when first needed; used by " + who
	case "untrusted":
		st.Status, st.Ask = "Not trusted; used by "+who, "Review and trust "+name+"?"+need
		st.Commands = append([]string{product.Command + " apps trust " + name + " --check --json   # show me its scripts before asking"}, lines...)
	case "missing":
		st.Status, st.Ask, st.Commands = "Not installed; used by "+who, "Install "+name+"?"+need, []string{Fix(f.Fix)}
	case "shipped":
		st.Status, st.Ask, st.Commands = "Not installed; used by "+who, "Install "+name+"?"+need, lines
	case "broken":
		st.Status, st.Ask = "Doesn't load; used by "+who, ""
	case "running":
		st.Status = "Running; used by " + who
	case "held":
		st.Status = words.Capitalize(Say(f.Why)) + "; used by " + who
	default:
		st.Status, st.Commands = "Not running; used by "+who, lines
	}
	if !f.Why.IsZero() && f.State != "held" {
		st.Status = words.Capitalize(Say(f.Why))
	}
}

func turnOnWords(st *SetupStep, f engine.SetupStepFacts, lines []string) {
	name := f.Subject
	check := product.Command + " " + edge.Tree + " trust " + name + " --check --json   # show me what it can reach before asking"
	if f.Section == edge.EventNouns {
		st.Status = words.Capitalize(Say(f.Why))
		st.Ask = "Trust " + name + " (and what it depends on, if it isn't trusted) to run when its events come?"
		st.Commands = append([]string{product.Command + " " + edge.Tree + " trust " + name + " --check --json   # show me what it acts on and can reach before asking"}, lines...)
		return
	}
	st.Commands = lines
	f.When = scheduleText(f.When)
	switch {
	case !f.Trusted:
		st.Status = words.Capitalize(Say(f.Why))
		st.Ask = "Trust " + name + " to run for real with what it can reach"
		switch {
		case f.Paused:
			st.Status += "; paused (" + f.When + ")"
			st.Ask += ", and run it on its schedule (" + f.When + ")"
		case f.When != "":
			st.Status += ", so it can't run on its schedule (" + f.When + ")"
		}
		st.Ask += "?"
		st.Commands = append([]string{check}, lines...)
	case f.Paused:
		st.Status = "Trusted, but paused: it doesn't run on its schedule (" + f.When + ")"
		st.Ask = "Run " + name + " on its schedule (" + f.When + ")?"
	case f.When != "":
		st.Status = "Trusted; runs on its schedule: " + f.When
	default:
		st.Status = "Trusted; it has no schedule, so it runs when started"
	}
}

func actionLines(as engine.Actions) []string {
	var out []string
	for _, a := range as {
		if !a.Line {
			continue
		}
		args := Command(a)
		quoted := make([]string, len(args))
		for i, x := range args {
			quoted[i] = shellQuote(x)
		}
		out = append(out, product.Command+" "+strings.Join(quoted, " "))
	}
	return out
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func loginArgs(name string) []string {
	if product.Server() {
		return []string{"auth", "login", name}
	}
	return []string{"auth", "login", name, "--browser"}
}

func loginHow() string {
	if product.Server() {
		return "It runs in this terminal: it asks for a key, or prints an address to open in a browser on any machine."
	}
	return "It opens the browser."
}
