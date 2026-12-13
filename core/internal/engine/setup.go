package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type SetupOutput struct {
	Steps     []SetupStep  `json:"steps"`
	Groups    []SetupGroup `json:"groups" desc:"Groups are the groups steps are shown in, in order, each with its\nprogress in words; a step names its group."`
	Done      bool         `json:"done" desc:"Done is true when every step that isn't optional is; Remaining counts\nthose that aren't."`
	Remaining int          `json:"remaining"`
}

type SetupGroup struct {
	Title       string `json:"title"`
	Single      bool   `json:"single,omitempty" desc:"Single is true for a group shown as one prominent step (templates, the\nmodel backend, plan usage, Claude Code)."`
	Progress    string `json:"progress" desc:"Progress says how many of its steps are done (\"2 of 3 done\")."`
	steps, done int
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
	if err := a.MigrationProblem(); err != nil {
		steps = append(steps, SetupStep{Step: StepData, Subject: a.Layout.Data(), Title: "Convert the data folder", Status: words.Capitalize(err.Error()),
			Commands: []string{product.Command + " doctor   # says what's wrong; the next command tries again once it's fixed"}})
	}
	for _, left := range a.Layout.LeftAsIs() {
		steps = append(steps, SetupStep{Step: StepData, Subject: a.Layout.Data(), Title: "Convert what an earlier version left", Status: words.Capitalize(left),
			Commands: []string{product.Command + " doctor   # left as it was; the next command tries again once it's fixed"}})
	}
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

	out := SetupOutput{Steps: steps, Groups: []SetupGroup{}}
	for i, st := range steps {
		g := setupGroups[st.Step]
		steps[i].Group = g
		if len(out.Groups) == 0 || out.Groups[len(out.Groups)-1].Title != g {
			out.Groups = append(out.Groups, SetupGroup{Title: g, Single: singleSetupGroups[st.Step]})
		}
		group := &out.Groups[len(out.Groups)-1]
		group.steps++
		if st.Done {
			group.done++
		}
		group.Progress = setupProgress(st.Step, group.done, group.steps)
		if !st.Done && !st.Optional {
			out.Remaining++
		}
	}
	out.Done = out.Remaining == 0
	return out, nil
}

func templatesStep(names []string, offered int) SetupStep {
	st := SetupStep{Step: StepTemplates, Title: "Templates", Done: len(names) > 0, Optional: true, Status: "No " + vocabulary.ClockNouns + " installed yet",
		Ask: "First, on its own: which of the templates' projects do you work on (name each one, even if there's " +
			"only one)? Then, each template as its own choice: which should be installed as " + vocabulary.ClockNouns + ", of those of " +
			"your projects and those for any project? Templates with the same name are alternatives. An " + vocabulary.Noun + " on events comes " +
			"with the stream it listens to (with): it's one choice, installed together. None are picked by default.",
		Commands: []string{
			product.Command + " templates list --json   # each template's project (none: for any project); offer only the ones of the projects they work on, and those with none, and only those with supportsBackend (the others need another llm.backend); an " + vocabulary.Noun + " whose with has a stream is one choice with it, its params theirs together",
			product.Command + " templates install <template> [--set <param>=<value>]...",
		}}
	if offered == 0 {
		st.Ask = "There are no templates to install. Write an " + vocabulary.Noun + " of your own instead, or skip this step."
		st.Commands = []string{product.Command + " " + vocabulary.Tree + " create <name> --from <file>   # an " + vocabulary.Noun + " of their own, written with them"}
	}
	if st.Done {
		st.Status = vocabulary.Titles + " installed: " + strings.Join(names, ", ")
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
		Ask:      "Which backend should run your " + vocabulary.ClockNouns + "?\n" + strings.Join(ChoiceLines(def, "- ", ": "), "\n"),
		Commands: []string{product.Command + " settings set " + def.Key + " <" + strings.Join(def.Enum, "|") + ">"}}
	if b.SignIn != "" {
		st.does("sign-in", loginArgs(b.SignIn)...).Label = "Enter API Key…"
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
	if err != nil || b.Usage().Kind() != usage.KindPlan {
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
	}
	st.does("install", "usage", "statusline", "install").Label = "Set Up"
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
		Status: c.CLI + " has " + product.Command + "'s MCP server: " + c.Lists}
	st.does("connect", "mcp", "connect")
	if why != "" {
		st.Status = words.Capitalize(why)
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
		problems = append(problems, SetupStep{Step: StepFix, Subject: name, Title: "Fix " + name,
			Status: words.Capitalize(why), Commands: commands})
		problems[len(problems)-1].Actions.add("show", vocabulary.Tree, "show", name).Label = "Open " + name + "…"
	}
	for _, b := range broken {
		fix(b.Name, b.Err.Error())
		problems[len(problems)-1].Section = storeNamed(a.Layout, b.Name).shown.Section
	}
	for _, x := range all {
		rd := a.Assess(x)
		from := len(problems)
		if rd.broken {
			fix(x.Name(), rd.Problems[0].Text())
		} else {
			for _, p := range rd.Problems {
				if !stepped[p.About] {
					fix(x.Name(), p.Text())
				}
			}
			if t := x.trigger.turnOn(a, x, rd); t.Step != "" {
				turnOns = append(turnOns, t.SetupStep)
				turnOns[len(turnOns)-1].Section = x.store.shown.Section
			}
		}
		for i := from; i < len(problems); i++ {
			problems[i].Section = x.store.shown.Section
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
	x, ok := a.signInSet().Find(s.name)
	who := strings.Join(namesOf(users, false), ", ")
	if !ok || who == "" {
		return SetupStep{}, false
	}
	v := s.view(a, dependents{})
	title := "Sign in to " + s.name
	if v.AccountOf != "" {
		title += " (an account of " + v.AccountOf + ")"
	}
	st := SetupStep{Step: StepSignIn, Subject: s.name, Title: title, Done: v.SignedIn,
		Status: "Signed in; used by " + who,
		Ask:    "Sign in to " + s.name + "? " + loginHow(),
	}
	st.does("sign-in", loginArgs(s.name)...).Label = "Sign In…"
	if !v.SignedIn {
		st.Status, st.SignIn, st.Prepare = "Not signed in; used by "+who, s.name, x.Prepare
	}
	return st, true
}

func (p Permission) setupStep(a *App, users []DependentRow) (SetupStep, bool) {
	v := p.view(a, dependents{})
	who := strings.Join(namesOf(users, false), ", ")
	st := SetupStep{Step: StepPermission, Subject: p.id, Title: "Allow " + v.Label, Done: !v.Blocks,
		Status: v.StateText + "; needed by " + who}
	if v.Blocks && v.SettingsURL != "" {
		st.Ask = "Ask the OS to allow " + v.Label + " for " + product.Name + "? " + who + " need it."
		st.does("allow", "permissions", "request", p.id)
	} else if v.Blocks {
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
		st.Status, st.Ask = "Not trusted; used by "+who, "Review and trust "+name+"?"+need
		st.Actions.add("review", "apps", "trust", name, "--check")
		t := st.does("trust", "apps", "trust", name, "--yes")
		t.Review, t.Confirm = true, &Confirm{Title: "Trust"}
		st.Commands = append([]string{product.Command + " apps trust " + name + " --check --json   # show me its scripts before asking"}, st.Commands...)
	case v.Problem != "" && v.Fix != "":
		st.Status, st.Ask, st.Commands = "Not installed; used by "+who, "Install "+name+"?"+need, []string{v.Fix}
		if t := shippedApp(name); t != nil {
			st.Commands = nil
			st.does("install", "templates", "install", t.ID)
		}
	case v.Problem != "":
		st.Status, st.Ask = "Doesn't load; used by "+who, ""
	case failure != nil:
		st.does("open", "apps", "open", name).Help = openHelp
	case v.Running:
		st.Done, st.Status = true, "Running; used by "+who
	case len(v.HeldBy) > 0:
		st.Done, st.Status = true, words.Capitalize(heldText(name, v.HeldBy))+"; used by "+who
	default:
		st.Status = "Not running; used by " + who
		st.does("open", "apps", "open", name).Help = openHelp
	}
	if failure != nil {
		st.Status = words.Capitalize(failure.Text())
	}
	return st, true
}
