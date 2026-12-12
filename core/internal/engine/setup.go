package engine

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type SetupStep struct {
	Step     string   `json:"step" jsonschema:"enum=templates,enum=backend,enum=routine,enum=sign-in,enum=turn-on,enum=usage,enum=mcp,enum=app" desc:"Step is what it sets up."`
	Subject  string   `json:"subject,omitempty" desc:"Subject is the server or routine it's about (routine, sign-in, turn-on)."`
	Hook     bool     "json:\"hook,omitempty\" desc:\"Hook is true when Subject is a hook (a turn-on step): turning it on\\ntrusts it, and its stream when that isn't trusted (`hooks trust`).\""
	Title    string   `json:"title" desc:"Title names the step (\"Model backend\", \"Sign in to tracker\")."`
	Done     bool     `json:"done"`
	Optional bool     `json:"optional,omitempty" desc:"Optional steps don't keep setup from being done: installing templates,\nand resuming a trusted routine once another routine already runs on its\nschedule (a paused one may be paused on purpose)."`
	Auto     bool     `json:"auto,omitempty" desc:"Auto steps are done without asking: the interactive setup and\nfrontends run its commands as soon as they come to it (connecting\nClaude Code to the app's MCP server). Ask is empty."`
	Status   string   `json:"status" desc:"Status says where it stands, and Ask what to ask me before doing it, in\nwords for me."`
	Ask      string   `json:"ask,omitempty"`
	Prepare  string   "json:\"prepare,omitempty\" desc:\"Prepare is what to do outside the app before signing in (a sign-in\\nstep whose plugin needs it, e.g. creating a Slack app): numbered steps\\nto show, and have done, first. `auth login` shows them too.\""
	SignIn   string   "json:\"signIn,omitempty\" desc:\"SignIn is what the step still needs signed in (`auth login <signIn>`,\\nwith --browser on a desktop): a server, or the api backend's key.\""
	Setting  string   `json:"setting,omitempty" desc:"Setting is the setting the step chooses, for frontends to show and set\n(backend: llm.backend)."`
	Settings []string `json:"settings,omitempty" desc:"Settings are further settings the step needs set, for frontends to show\nand set with each setting's own control (backend: the api backend's\nURL and model)."`
	Commands []string `json:"commands,omitempty" desc:"Commands do the step once I've answered: placeholders in <angle\nbrackets> are my answers, and a trailing # comment says when a command\napplies or what to do with its output."`
}

type SetupOutput struct {
	Steps     []SetupStep `json:"steps"`
	Done      bool        `json:"done" desc:"Done is true when every step that isn't optional is; Remaining counts\nthose that aren't."`
	Remaining int         `json:"remaining"`
}

const (
	StepTemplates = "templates"
	StepBackend   = "backend"
	StepRoutine   = "routine"
	StepSignIn    = "sign-in"
	StepTurnOn    = "turn-on"
	StepUsage     = "usage"
	StepMCP       = "mcp"
	StepApp       = "app"
)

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
	set, err := routines.Load(a.Layout.Routines())
	if err != nil {
		return SetupOutput{}, err
	}
	backend, err := a.backendStep()
	if err != nil {
		return SetupOutput{}, err
	}
	steps := []SetupStep{templatesStep(set, a.templatesOffered()), backend}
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
	loaded, problems, err := a.loadRoutines()
	if err != nil {
		return SetupOutput{}, err
	}
	steps = append(steps, problems...)
	users, err := a.dependents()
	if err != nil {
		return SetupOutput{}, err
	}
	steps = append(steps, a.signInSteps(users)...)
	apps, err := a.appSteps(users)
	if err != nil {
		return SetupOutput{}, err
	}
	steps = append(steps, apps...)
	turnOns, err := a.turnOnSteps(loaded)
	if err != nil {
		return SetupOutput{}, err
	}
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

func templatesStep(set *routines.Set, offered int) SetupStep {
	st := SetupStep{Step: StepTemplates, Title: "Templates", Done: len(set.Routines) > 0, Optional: true, Status: "No routines installed yet",
		Ask: "First, on its own: which of the templates' projects do you work on (name each one, even if there's " +
			"only one)? Then, each template as its own choice: which should be installed as routines, of those of " +
			"your projects and those for any project? Templates with the same name are alternatives. A hook comes " +
			"with the stream it listens to (withStream): it's one choice, installed together. None are picked by default.",
		Commands: []string{
			product.Command + " templates list --json   # each template's project (none: for any project); offer only the ones of the projects they work on, and those with none, and only those with supportsBackend (the others need another llm.backend); a hook with withStream is one choice with its stream, its params theirs together",
			product.Command + " templates install <template> [--set <param>=<value>]...",
		}}
	if offered == 0 {
		st.Ask = "There are no templates to install. Write a routine of your own instead, or skip this step."
		st.Commands = []string{product.Command + " routines create <name> --from <file>   # a routine of their own, written with them"}
	}
	if st.Done {
		names := make([]string, 0, len(set.Routines))
		for _, r := range set.Routines {
			names = append(names, r.Name)
		}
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

type loadedRoutine struct {
	*Hook
	cfg RunConfig
}

func (a *App) loadRoutines() ([]loadedRoutine, []SetupStep, error) {
	all, broken, err := a.All()
	if err != nil {
		return nil, nil, err
	}
	var loaded []loadedRoutine
	var problems []SetupStep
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
			if p.Outcome == runstatus.OutcomeNeedsReauth {
				continue
			}
			if p.Permission != "" && p.Open != "" {
				fix(x.Name(), p.Text, product.Command+" permissions request "+p.Permission)
				continue
			}
			fix(x.Name(), p.Text)
		}
		loaded = append(loaded, loadedRoutine{x, rd.Config})
	}
	return loaded, problems, nil
}

func (a *App) signInSteps(users dependents) []SetupStep {
	var steps []SetupStep
	signIns := a.signInSet()
	for _, s := range signIns.List {
		who := users.of(SignIn{s.Name, ""}, false)
		for _, name := range users.of(SignIn{s.Name, s.Kind}, false) {
			if !slices.Contains(who, name) {
				who = append(who, name)
			}
		}
		if len(who) == 0 {
			continue
		}
		in := signIns.State(s).SignedIn
		title := "Sign in to " + s.Name
		if s.AccountOf != "" {
			title += " (an account of " + s.AccountOf + ")"
		}
		st := SetupStep{Step: StepSignIn, Subject: s.Name, Title: title, Done: in,
			Status:   "Signed in; used by " + strings.Join(who, ", "),
			Ask:      "Sign in to " + s.Name + "? " + loginHow(),
			Commands: []string{loginCommand(s.Name)}}
		if !in {
			st.Status, st.SignIn, st.Prepare = "Not signed in; used by "+strings.Join(who, ", "), s.Name, s.Prepare
		}
		steps = append(steps, st)
	}
	return steps
}

func (a *App) turnOnSteps(loaded []loadedRoutine) ([]SetupStep, error) {
	if hooks, _, err := a.Hooks(); err == nil {
		for _, x := range hooks {
			if c, err := a.RunConfig(x); err == nil {
				loaded = append(loaded, loadedRoutine{x, c})
			}
		}
	}
	steps := make([]SetupStep, 0, len(loaded))
	for _, r := range loaded {
		t, err := r.trigger.turnOn(a, r.Hook, r.cfg)
		if err != nil {
			return nil, err
		}
		if t.step != nil {
			steps = append(steps, turnOnStepOf(r.Hook, *t.step))
		}
	}
	return steps, nil
}

func turnOnStepOf(x *Hook, st turnOnStep) SetupStep {
	return SetupStep{Step: StepTurnOn, Subject: x.Name(), Hook: x.IsHook(), Title: "Turn on " + x.Name(), Done: st.done,
		Optional: st.optional, Status: st.status, Ask: st.ask, Commands: st.commands}
}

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

func (a *App) appSteps(users dependents) ([]SetupStep, error) {
	needs := map[string][]string{}
	for r, who := range users {
		if _, ok := r.Dependency.(Resolvable); ok && !r.Off {
			needs[r.Name()] = who
		}
	}
	failures := map[string]*problem.Problem{}
	for _, name := range apps.ClosedApps(a.Layout.Locks()) {
		if p := a.reopenFailure(name); p != nil {
			failures[name] = p
			if _, needed := needs[name]; !needed {
				needs[name] = nil
			}
		}
	}
	steps := make([]SetupStep, 0, len(needs))
	for _, name := range slices.Sorted(maps.Keys(needs)) {
		who := strings.Join(needs[name], ", ")
		need := " " + who + " need it."
		st := SetupStep{Step: StepApp, Subject: name, Title: "Keep " + name + " running", Ask: "Open " + name + "? " + who + " need it running."}
		if who == "" {
			need = " It was running before its holds."
			st.Title, st.Ask = "Reopen "+name, "Open "+name+" again?"+need
		}
		switch d, state, _ := a.appState(name); {
		case state == appMissing && shippedApp(name) != nil && failures[name] == nil:
			st.Done, st.Status = true, "Installed when first needed; used by "+who
		case state == appMissing:
			st.Status, st.Ask, st.Commands = "Not installed; used by "+who, "Install "+name+"?"+need, []string{appInstallFix(name)}
		case state == appBroken:
			st.Status, st.Ask = "Doesn't load; used by "+who, ""
		case state == appUntrusted:
			st.Status, st.Ask, st.Commands = "Not trusted; used by "+who, "Review and trust "+name+"?"+need,
				[]string{product.Command + " apps trust " + shellQuote(name) + " --yes"}
		case failures[name] != nil:
			st.Commands = []string{product.Command + " apps open " + shellQuote(name)}
		case a.appRunning(d):
			st.Done, st.Status = true, "Running; used by "+who
		case len(a.heldBy(name)) > 0:
			st.Done, st.Status = true, problem.Capitalize(heldText(name, a.heldBy(name)))+"; used by "+who
		default:
			st.Status, st.Commands = "Not running; used by "+who, []string{product.Command + " apps open " + shellQuote(name)}
		}
		if failures[name] != nil {
			st.Status = problem.Capitalize(failures[name].Text)
		}
		steps = append(steps, st)
	}
	return steps, nil
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
