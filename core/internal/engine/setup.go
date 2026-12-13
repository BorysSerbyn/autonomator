package engine

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/statusline"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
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

func (a *App) Setup() (SetupFacts, error) {
	installed, _, err := a.Runnables()
	if err != nil {
		return SetupFacts{}, err
	}
	names := make([]string, 0, len(installed))
	for _, x := range installed {
		names = append(names, x.Name())
	}
	backend, err := a.backendStep()
	if err != nil {
		return SetupFacts{}, err
	}
	steps := []SetupStepFacts{templatesStep(names, a.templatesOffered()), backend}
	if err := a.MigrationProblem(); err != nil {
		steps = append(steps, SetupStepFacts{Step: StepData, Subject: a.Layout.Data(), Title: "Convert the data folder", State: "migration", Why: said.So("text", err.Error())})
	}
	for _, left := range a.Layout.LeftAsIs() {
		steps = append(steps, SetupStepFacts{Step: StepData, Subject: a.Layout.Data(), Title: "Convert what an earlier version left", State: "left", Why: said.So("text", left)})
	}
	if st, ok, err := a.usageStep(); err != nil {
		return SetupFacts{}, err
	} else if ok {
		steps = append(steps, st)
	}
	if st, ok, err := a.MCPStep(); err != nil {
		return SetupFacts{}, err
	} else if ok {
		steps = append(steps, st)
	}
	dependencies, stepped := a.dependencySteps()
	problems, turnOns, err := a.runnableSteps(stepped)
	if err != nil {
		return SetupFacts{}, err
	}
	steps = append(steps, problems...)
	steps = append(steps, dependencies...)
	steps = append(steps, turnOns...)

	out := SetupFacts{Steps: steps}
	for _, st := range steps {
		if !st.Done && !st.Optional {
			out.Remaining++
		}
	}
	out.Done = out.Remaining == 0
	return out, nil
}

func templatesStep(names []string, offered int) SetupStepFacts {
	return SetupStepFacts{Step: StepTemplates, Title: "Templates", Done: len(names) > 0, Optional: true, Names: names, Offered: offered}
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

func (a *App) backendStep() (SetupStepFacts, error) {
	b, err := a.BackendReady()
	if err != nil {
		return SetupStepFacts{}, err
	}
	def, _ := settings.Lookup("llm.backend")
	backend, err := a.Backend()
	if err != nil {
		return SetupStepFacts{}, err
	}
	st := SetupStepFacts{Step: StepBackend, Title: "Model backend", Done: b.Problem.IsZero(), Why: b.Status(), SignIn: b.SignIn,
		Setting: def.Key, Settings: backend.Info().Settings, Backend: b.Name}
	if b.SignIn != "" {
		st.does("sign-in", "", b.SignIn)
	}
	vals, err := a.Settings()
	if err != nil {
		return SetupStepFacts{}, err
	}
	st.APIURL = vals.String(api.URLSetting)
	return st, nil
}

func (a *App) usageStep() (SetupStepFacts, bool, error) {
	b, err := a.Backend()
	if err != nil || b.Usage().Kind() != usage.KindPlan {
		return SetupStepFacts{}, false, err
	}
	plan, err := usage.LoadPlan(a.Layout.PlanUsage())
	if err != nil || !plan.CantRead() {
		return SetupStepFacts{}, false, err
	}
	format, err := claudecode.StatusLine(a.LLMEnv())
	if err != nil {
		return SetupStepFacts{}, false, nil
	}
	installed, err := statusline.Installed(format)
	if err != nil {
		return SetupStepFacts{}, false, err
	}
	st := SetupStepFacts{Step: StepUsage, Title: "Plan usage", Done: installed, Why: said.So("text", plan.TryError)}
	st.does("install", "usage", "")
	return st, true, nil
}

func (a *App) MCPStep() (SetupStepFacts, bool, error) {
	b, err := a.Backend()
	if err != nil {
		return SetupStepFacts{}, false, err
	}
	c, ok := b.MCP()
	if !ok {
		return SetupStepFacts{}, false, nil
	}
	why, err := c.Check(context.Background())
	if err != nil {
		return SetupStepFacts{}, false, err
	}
	st := SetupStepFacts{Step: StepMCP, Title: c.CLI + " connection", Done: why == "", Auto: true, Why: said.So("text", why), CLI: c.CLI, Lists: c.Lists}
	st.does("connect", "mcp", "")
	return st, true, nil
}

func (a *App) runnableSteps(stepped map[problem.Thing]bool) (problems, turnOns []SetupStepFacts, err error) {
	all, broken, err := a.Runnables()
	if err != nil {
		return nil, nil, err
	}
	fix := func(name string, why said.Text) {
		problems = append(problems, SetupStepFacts{Step: StepFix, Subject: name, Title: "Fix " + name, Why: why})
		problems[len(problems)-1].Actions.add("show", storeNamed(a.Layout, name).Name(), name)
	}
	for _, b := range broken {
		fix(b.Name, said.TextOf(b.Err))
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
				turnOns = append(turnOns, t.SetupStepFacts)
				turnOns[len(turnOns)-1].Section = x.store.shown.Section
			}
		}
		for i := from; i < len(problems); i++ {
			problems[i].Section = x.store.shown.Section
		}
	}
	return problems, turnOns, nil
}

func (a *App) dependencySteps() ([]SetupStepFacts, map[problem.Thing]bool) {
	var steps []SetupStepFacts
	stepped := map[problem.Thing]bool{}
	step := func(d Dependency, users []DependentFacts) {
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
	slices.SortFunc(steps, func(x, y SetupStepFacts) int {
		return cmp.Or(strings.Compare(x.Step, y.Step), strings.Compare(x.Subject, y.Subject))
	})
	return steps, stepped
}

func (s SignIn) setupStep(a *App, users []DependentFacts) (SetupStepFacts, bool) {
	x, ok := a.signInSet().Find(s.name)
	who := strings.Join(namesOf(users, false), ", ")
	if !ok || who == "" {
		return SetupStepFacts{}, false
	}
	v := s.view(a, dependents{})
	title := "Sign in to " + s.name
	if v.AccountOf != "" {
		title += " (an account of " + v.AccountOf + ")"
	}
	st := SetupStepFacts{Step: StepSignIn, Subject: s.name, Title: title, Done: v.SignedIn, Who: namesOf(users, false)}
	st.does("sign-in", "", s.name)
	if !v.SignedIn {
		st.SignIn, st.Prepare = s.name, x.Prepare
	}
	return st, true
}

func (p Permission) setupStep(a *App, users []DependentFacts) (SetupStepFacts, bool) {
	v := p.view(a, dependents{})
	who := strings.Join(namesOf(users, false), ", ")
	st := SetupStepFacts{Step: StepPermission, Subject: p.id, Title: "Allow " + v.Label, Done: !v.Blocks, Who: namesOf(users, false),
		Label: v.Label, Why: said.So("text", v.StateText), Blocks: v.Blocks, Openable: v.SettingsURL != "", Fix: v.Fix}
	if v.Blocks && v.SettingsURL != "" {
		st.does("allow", "permissions", p.id)
	}
	return st, who != ""
}

func (Stream) setupStep(*App, []DependentFacts) (SetupStepFacts, bool) {
	return SetupStepFacts{}, false
}
func (Plugin) setupStep(*App, []DependentFacts) (SetupStepFacts, bool) {
	return SetupStepFacts{}, false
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

func (e ExternalApp) setupStep(a *App, users []DependentFacts) (SetupStepFacts, bool) {
	name, failure := e.name, a.reopenFailure(e.name)
	who := namesOf(users, false)
	if len(who) == 0 && failure == nil {
		return SetupStepFacts{}, false
	}
	st := SetupStepFacts{Step: StepApp, Subject: name, Title: "Keep " + name + " running", Who: who}
	if len(who) == 0 {
		st.Title = "Reopen " + name
	}
	switch v := e.view(a, dependents{}); {
	case v.Path == "" && v.Problem.IsZero() && failure == nil:
		st.Done, st.State = true, "later"
	case !v.Untrusted.IsZero():
		st.State = "untrusted"
		st.Actions.add("review", "apps", name)
		st.does("trust", "apps", name).Review = true
	case !v.Problem.IsZero() && !v.Fix.IsZero():
		st.State, st.Fix = "missing", v.Fix
		if t := shippedApp(name); t != nil {
			st.State, st.Fix = "shipped", said.Text{}
			st.does("install", "templates", t.ID)
		}
	case !v.Problem.IsZero():
		st.State = "broken"
	case failure != nil:
		st.State = "closed"
		st.does("open", "apps", name)
	case v.Running:
		st.Done, st.State = true, "running"
	case len(v.HeldBy) > 0:
		st.Done, st.State, st.Why = true, "held", said.So("held-by", append([]string{name}, v.HeldBy...)...)
	default:
		st.State = "closed"
		st.does("open", "apps", name)
	}
	if failure != nil {
		st.Why = failure.Text()
	}
	return st, true
}
