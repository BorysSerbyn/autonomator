package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type SetupOutput struct {
	Steps     []SetupStep `json:"steps"`
	Done      bool        `json:"done" desc:"Done is true when every step that isn't optional is; Remaining counts\nthose that aren't."`
	Remaining int         `json:"remaining"`
}

func (a *App) SetupLeft() ([]string, error) {
	out, err := a.Setup()
	if err != nil {
		return nil, err
	}
	var left []string
	for _, st := range out.Steps {
		if !st.Done && !st.Optional {
			left = append(left, st.Title)
		}
	}
	return left, nil
}

func (a *App) RecordSetup(now time.Time) (left []string, read bool, err error) {
	if left, err = a.SetupLeft(); err != nil {
		return nil, false, fmt.Errorf("setup: %w", err)
	}
	if err := runstatus.SetSetup(a.Layout.RunStatus(), left, now); err != nil {
		return left, true, fmt.Errorf("run status: %w", err)
	}
	return left, true, nil
}

func (a *App) Setup() (SetupOutput, error) {
	installed, _, err := a.Runnables()
	if err != nil {
		return SetupOutput{}, err
	}
	names := make([]string, 0, len(installed))
	for _, x := range installed {
		names = append(names, x.Name())
	}
	backend, err := a.backendStep()
	if err != nil {
		return SetupOutput{}, err
	}
	steps := []SetupStep{templatesStep(names, a.templatesOffered()), backend}
	if st, ok, err := a.usageStep(); err != nil {
		return SetupOutput{}, err
	} else if ok {
		steps = append(steps, st)
	}
	if st, ok, err := a.MCPStep(); err != nil {
		return SetupOutput{}, err
	} else if ok {
		steps = append(steps, st)
	}
	dependencies, stepped := a.dependencySteps()
	problems, turnOns, err := a.runnableSteps(stepped)
	if err != nil {
		return SetupOutput{}, err
	}
	steps = append(steps, problems...)
	steps = append(steps, dependencies...)
	steps = append(steps, turnOns...)

	out := SetupOutput{Steps: steps}
	for _, st := range steps {
		if !st.Done && !st.Optional {
			out.Remaining++
		}
	}
	out.Done = out.Remaining == 0
	return out, nil
}

func templatesStep(names []string, offered int) SetupStep {
	st := SetupStep{Step: StepTemplates, Title: "Templates", Done: len(names) > 0, Optional: true, Status: "No routines installed yet",
		Ask: "First, on its own: which of the templates' projects do you work on (name each one, even if there's " +
			"only one)? Then, each template as its own choice: which should be installed as routines, of those of " +
			"your projects and those for any project? Templates with the same name are alternatives. A routine on events comes " +
			"with the stream it listens to (withStream): it's one choice, installed together. None are picked by default.",
		Commands: []string{
			product.Command + " templates list --json   # each template's project (none: for any project); offer only the ones of the projects they work on, and those with none, and only those with supportsBackend (the others need another llm.backend); a routine with withStream is one choice with its stream, its params theirs together",
			product.Command + " templates install <template> [--set <param>=<value>]...",
		}}
	if offered == 0 {
		st.Ask = "There are no templates to install. Write a routine of your own instead, or skip this step."
		st.Commands = []string{product.Command + " routines create <name> --from <file>   # a routine of their own, written with them"}
	}
	if st.Done {
		st.Status = "Routines installed: " + strings.Join(names, ", ")
	}
	return st
}

func (a *App) templatesOffered() int {
	rows, err := a.Templates(false)
	if err != nil {
		return 0
	}
	n := 0
	for _, t := range rows {
		if t.Installable() {
			n++
		}
	}
	return n
}

func (a *App) backendStep() (SetupStep, error) {
	b, err := a.BackendReady()
	if err != nil {
		return SetupStep{}, err
	}
	def, _ := settings.Lookup("llm.backend")
	backend, err := a.Backend()
	if err != nil {
		return SetupStep{}, err
	}
	st := SetupStep{Step: StepBackend, Title: "Model backend", Done: b.Problem == "", Status: b.Status(), SignIn: b.SignIn,
		Setting: def.Key, Settings: backend.Info().Settings,
		Ask:      "Which backend should run your routines?\n" + strings.Join(ChoiceLines(def, "- ", ": "), "\n"),
		Commands: []string{product.Command + " settings set " + def.Key + " <" + strings.Join(def.Enum, "|") + ">"}}
	if b.SignIn != "" {
		st.Commands = append(st.Commands, loginCommand(b.SignIn))
	}
	vals, err := a.Settings()
	if err != nil {
		return SetupStep{}, err
	}
	ask, commands, keyNote := api.SetupHints(product.Command, vals.String(api.URLSetting))
	if b.Name == api.APIBackend && b.Problem != "" {
		st.Ask += ask
	}
	if st.Commands = append(st.Commands, commands...); b.SignIn == "" {
		st.Commands = append(st.Commands, loginCommand(api.APIBackend)+keyNote)
	}
	return st, nil
}

func (a *App) usageStep() (SetupStep, bool, error) {
	b, err := a.Backend()
	if err != nil || b.Usage() != usage.KindPlan {
		return SetupStep{}, false, err
	}
	plan, err := usage.LoadPlan(a.Layout.PlanUsage())
	if err != nil || !plan.CantRead() {
		return SetupStep{}, false, err
	}
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return SetupStep{}, false, nil
	}
	installed, err := statusline.Installed(format)
	if err != nil {
		return SetupStep{}, false, err
	}
	st := SetupStep{Step: StepUsage, Title: "Plan usage", Done: installed,
		Status: "Read from your Claude Code status line (Claude Code's /usage can't be read)",
		Ask: "The app can't read your Claude plan's usage from Claude Code right now. Read it from your Claude Code " +
			"status line instead? Your status line keeps showing what it shows now.",
		Commands: []string{product.Command + " usage statusline install"}}
	if !installed {
		st.Status = "Can't be read from Claude Code's /usage: " + plan.TryError
	}
	return st, true, nil
}

func (a *App) MCPStep() (SetupStep, bool, error) {
	b, err := a.Backend()
	if err != nil {
		return SetupStep{}, false, err
	}
	c, ok := b.MCP()
	if !ok {
		return SetupStep{}, false, nil
	}
	why, err := c.Check(context.Background())
	if err != nil {
		return SetupStep{}, false, err
	}
	st := SetupStep{Step: StepMCP, Title: c.CLI + " connection", Done: why == "", Auto: true,
		Status:   c.CLI + " has " + product.Command + "'s MCP server: " + c.Lists,
		Commands: []string{product.Command + " mcp connect"}}
	if why != "" {
		st.Status = problem.Capitalize(why)
	}
	return st, true, nil
}

func (a *App) runnableSteps(stepped map[problem.Thing]bool) (problems, turnOns []SetupStep, err error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return nil, nil, err
	}
	fix := func(name, why string, commands ...string) {
		if len(commands) == 0 {
			commands = []string{product.Command + " doctor   # says what's wrong and how to fix it"}
		}
		problems = append(problems, SetupStep{Step: StepRoutine, Subject: name, Title: "Fix " + name,
			Status: problem.Capitalize(why), Commands: commands})
	}
	for _, b := range broken {
		fix(b.Name, b.Err.Error())
	}
	for _, x := range all {
		rd := a.Assess(x)
		if rd.ConfigErr != nil {
			fix(x.Name(), rd.ConfigErr.Error())
			continue
		}
		for _, p := range rd.Problems {
			if !stepped[p.About] {
				fix(x.Name(), p.Text())
			}
		}
		if t := x.trigger.turnOn(a, x, rd); t.step != nil {
			st := t.step
			turnOns = append(turnOns, SetupStep{Step: StepTurnOn, Subject: x.Name(), Title: "Turn on " + x.Name(), Done: st.done,
				Optional: st.optional, Status: st.status, Ask: st.ask, Commands: st.commands})
		}
	}
	return problems, turnOns, nil
}

func (a *App) dependencySteps() ([]SetupStep, map[problem.Thing]bool) {
	var steps []SetupStep
	stepped := map[problem.Thing]bool{}
	step := func(d Dependency, users []DependentRow) {
		if st, ok := d.setupStep(a, users); ok && !stepped[d] {
			steps, stepped[d] = append(steps, st), true
		}
	}
	for d, users := range a.dependents().of {
		step(d, users)
	}
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		step(ExternalApp{name}, nil)
	}
	slices.SortFunc(steps, func(x, y SetupStep) int {
		return cmp.Or(strings.Compare(x.Step, y.Step), strings.Compare(x.Subject, y.Subject))
	})
	return steps, stepped
}

func (s SignIn) setupStep(a *App, users []DependentRow) (SetupStep, bool) {
	signIns := a.signInSet()
	x, ok := signIns.Find(s.name)
	who := strings.Join(namesOf(users, false), ", ")
	if !ok || who == "" {
		return SetupStep{}, false
	}
	in := signIns.State(x).SignedIn
	title := "Sign in to " + s.name
	if x.AccountOf != "" {
		title += " (an account of " + x.AccountOf + ")"
	}
	st := SetupStep{Step: StepSignIn, Subject: s.name, Title: title, Done: in,
		Status:   "Signed in; used by " + who,
		Ask:      "Sign in to " + s.name + "? " + loginHow(),
		Commands: []string{loginCommand(s.name)}}
	if !in {
		st.Status, st.SignIn, st.Prepare = "Not signed in; used by "+who, s.name, x.Prepare
	}
	return st, true
}

func (p Permission) setupStep(a *App, users []DependentRow) (SetupStep, bool) {
	v := p.view(a, dependents{})
	who := strings.Join(namesOf(users, false), ", ")
	st := SetupStep{Step: StepPermission, Subject: p.id, Title: "Allow " + v.Label, Done: !v.Blocks(),
		Status: problem.Capitalize(string(v.State)) + "; needed by " + who}
	if v.Blocks() && v.SettingsURL != "" {
		st.Ask, st.Commands = "Ask the OS to allow "+v.Label+" for "+product.Name+"? "+who+" need it.", []string{v.Fix}
	} else if v.Blocks() {
		st.Status += "; " + v.Fix
	}
	return st, who != ""
}

func (Stream) setupStep(*App, []DependentRow) (SetupStep, bool) { return SetupStep{}, false }
func (Plugin) setupStep(*App, []DependentRow) (SetupStep, bool) { return SetupStep{}, false }

func ChoiceLines(def settings.Setting, prefix, sep string) []string {
	width := 0
	for _, v := range def.Enum {
		width = max(width, len(v))
	}
	lines := make([]string, 0, len(def.Enum))
	for _, v := range def.Enum {
		help := def.EnumHelp[v]
		switch {
		case help == "":
			lines = append(lines, prefix+v)
		case sep == "  ":
			lines = append(lines, fmt.Sprintf("%s%-*s%s%s", prefix, width, v, sep, help))
		default:
			lines = append(lines, prefix+v+sep+help)
		}
	}
	return lines
}

func (e ExternalApp) setupStep(a *App, users []DependentRow) (SetupStep, bool) {
	name, failure := e.name, a.reopenFailure(e.name)
	who := strings.Join(namesOf(users, false), ", ")
	if who == "" && failure == nil {
		return SetupStep{}, false
	}
	need := " " + who + " need it."
	st := SetupStep{Step: StepApp, Subject: name, Title: "Keep " + name + " running", Ask: "Open " + name + "? " + who + " need it running."}
	if who == "" {
		need = " It was running before its holds."
		st.Title, st.Ask = "Reopen "+name, "Open "+name+" again?"+need
	}
	switch v := e.view(a, dependents{}); {
	case v.Path == "" && v.Problem == "" && failure == nil:
		st.Done, st.Status = true, "Installed when first needed; used by "+who
	case v.Untrusted != "":
		st.Status, st.Ask, st.Commands = "Not trusted; used by "+who, "Review and trust "+name+"?"+need,
			[]string{product.Command + " apps trust " + shellQuote(name) + " --yes"}
	case v.Problem != "" && v.Fix != "":
		st.Status, st.Ask, st.Commands = "Not installed; used by "+who, "Install "+name+"?"+need, []string{v.Fix}
	case v.Problem != "":
		st.Status, st.Ask = "Doesn't load; used by "+who, ""
	case failure != nil:
		st.Commands = []string{product.Command + " apps open " + shellQuote(name)}
	case v.Running:
		st.Done, st.Status = true, "Running; used by "+who
	case len(v.HeldBy) > 0:
		st.Done, st.Status = true, problem.Capitalize(heldText(name, v.HeldBy))+"; used by "+who
	default:
		st.Status, st.Commands = "Not running; used by "+who, []string{product.Command + " apps open " + shellQuote(name)}
	}
	if failure != nil {
		st.Status = problem.Capitalize(failure.Text())
	}
	return st, true
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
