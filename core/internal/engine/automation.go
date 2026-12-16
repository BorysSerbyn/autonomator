package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"
)

type action interface {
	approval(a *App) (trust.Approval, error)
	dependencies(a *App) Dependencies
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *Readiness)
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*prompts.Prompt, *prompts.Set)
	program() *programs.Program
	undeclaredOutcome() bool
	unusable(a *App) *problem.Problem
	memories() bool
	called() string
	stopGrace() time.Duration
	describe(a *App, v *HookFacts)
	inspect(ctx context.Context, a *App, x *Automation, v *HookFacts)
}

var slept = sysenv.Slept

type Automation struct {
	r       hooks.Definition
	trigger trigger
	action  action
}

func automationOf(r hooks.Definition, set *prompts.Set) *Automation {
	x := &Automation{r: r, trigger: onSchedule{}}
	if r.On != nil {
		x.trigger = &onEvents{name: r.Name, on: *r.On, batch: r.Batch}
	}
	if r.Prompt != nil {
		if set == nil {
			set = &prompts.Set{Partials: map[string]string{}}
		}
		x.action = &promptAction{p: *r.Prompt, set: set, stored: r.Stored}
	} else {
		x.action = &program{p: *r.Program, stored: r.Stored}
	}
	return x
}

func (x *Automation) Name() string { return x.r.Name }
func (x *Automation) Target() runstatus.Target {
	return runstatus.Target{Hook: x.Name(), Section: x.Section()}.Aimed("")
}
func (x *Automation) Path() string                 { return x.r.Path }
func (x *Automation) Description() string          { return x.r.Description }
func (x *Automation) Source() string               { return x.r.Source }
func (x *Automation) Settings() []settings.Setting { return x.r.Settings(x.key("")) }
func (x *Automation) Store() Store                 { return Hooks }
func (x *Automation) Section() string              { return x.r.Stored.Section }
func (x *Automation) secretPrefix() string         { return x.r.Stored.Secret }
func (x *Automation) dataDir(l Layout) string      { return l.in(x.r.Stored.Data, x.Name()) }
func (x *Automation) Called() string               { return x.action.called() }

func (x *Automation) secrets() []programs.Secret { return x.action.secrets() }

func (x *Automation) Prompt() *prompts.Prompt { p, _ := x.action.prompt(); return p }

func (x *Automation) Program() *programs.Program { return x.action.program() }

func (x *Automation) key(field string) string { return settingKey(x.Section(), x.Name(), field) }

func (x *Automation) problems(a *App, action []node) []problem.Problem {
	var out []problem.Problem
	var own []problem.Problem
	switch why, p := a.notTrusted(x); {
	case !why.IsZero():
		out = append(out, problem.Problem{What: said.T(x.Name()+" isn't trusted (", why, ")"), Fix: TrustCommand(x), Severity: problem.Error, Setup: true})
	case p != nil:
		out = append(out, problem.Problem{What: said.T(x.Name()+" ", p.What), Severity: problem.Error, Setup: true})
	}
	own = append(own, x.action.problems(a)...)
	if p := conflictIn(action); p != nil {
		own = append(own, *p)
	}
	own = append(own, x.trigger.problems(a)...)
	if x.action.undeclaredOutcome() {
		own = append(own, problem.Problem{What: said.T(prompts.ErrNoOutcome.Error() +
			"; until it does, it can report only done or failed, told nothing of what done means"), Severity: problem.Attention})
	}
	for _, p := range own {
		p.What = said.T(x.Name()+": ", p.What)
		out = append(out, p)
	}
	for i := range out {
		out[i].On = x
	}
	return out
}

func (x *Automation) Dependencies(a *App) Dependencies {
	return append(x.action.dependencies(a), x.trigger.dependencies()...)
}

func (x *Automation) walk(a *App) (all, action []node) {
	return x.Dependencies(a).walk(a), x.action.dependencies(a).walk(a)
}

func (x *Automation) approval(a *App) (trust.Approval, error) {
	ap, err := x.action.approval(a)
	ap.Trigger = x.trigger.approval()
	return ap, err
}

func (x *Automation) WriteWarning(writes []string) string { return x.trigger.writeWarning(writes) }

type hooksAsked struct {
	Names []string
	Check bool
}

func (a *App) HookViews(names ...string) ([]HookFacts, error) {
	return answered[[]HookFacts](a, &hooksAsked{Names: names})
}

func (a *App) CheckedHookViews(ctx context.Context, names ...string) ([]HookFacts, error) {
	return answeredBy[[]HookFacts](ctx, a, &hooksAsked{Names: names, Check: true})
}

func (q *hooksAsked) answer(ctx context.Context, g *graph) (any, error) {
	for _, name := range q.Names {
		_, _ = g.owner(name)
	}
	a := g.current()
	all, _, err := a.Runnables()
	if err != nil {
		return nil, err
	}
	runs, now := g.runs(), time.Now()
	out := []HookFacts{}
	for _, x := range all {
		if len(q.Names) > 0 && !slices.Contains(q.Names, x.Name()) {
			continue
		}
		rd := g.assess(x)
		if q.Check {
			rd.Check(ctx, a, x)
		}
		v := x.view(a, rd, runs, now)
		if q.Check {
			v.CheckedTools, v.Warnings = rd.Tools, rd.Warnings
		}
		out = append(out, v)
	}
	return out, nil
}

func (x *Automation) view(a *App, rd Readiness, facts *runstatus.Facts, now time.Time) HookFacts {
	v := HookFacts{Entry: a.entryOf(x, rd, facts.Ran(x.Name()), now), Called: x.action.called(), Path: x.Path(),
		Description: x.Description(), Tools: []string{}, BuiltinTools: []string{}}
	untrusted := rd.untrusted()
	v.Dependencies = a.dependencyRows(rd.all, untrusted...)
	if v.Trusted = len(untrusted) == 0; !v.Trusted {
		v.Untrusted = untrusted[0].What
	}
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
	}
	x.action.describe(a, &v)
	x.trigger.describe(a, &v, rd, now)
	v.Actions = x.actions(v, rd, a.needsTurnOn(x, rd))
	return v
}

func (x *Automation) entry(rd Readiness, now time.Time) runstatus.Entry {
	c := rd.Config
	e := runstatus.Entry{Name: x.Name(), Shown: runstatus.Shown{Section: x.Section()}, Enabled: rd.broken || c.Enabled}
	for _, p := range rd.Problems {
		e.Problems = append(e.Problems, runstatus.Problem{Text: p.What.String(), Fix: p.Fix.String(), Setup: p.Setup})
	}
	if on := x.On(); on != nil {
		e.Stream = on.Stream
	}
	if err := c.Schedule.Check(); c.Schedule != "" && err != nil {
		e.Problems = append(e.Problems, runstatus.Problem{Text: said.TextOf(err).String()})
	}
	if _, given := x.given(rd); given {
		e.NextRunAt = c.Next(x.Name(), now)
	}
	return e
}

func (x *Automation) given(rd Readiness) (on, ok bool) {
	c := rd.Config
	stalled := c.Schedule != "" && c.Enabled && !rd.runs() && !rd.onlyTrust()
	return c.Enabled && rd.runs(), !rd.broken && !stalled
}

func (x *Automation) actions(v HookFacts, rd Readiness, turnOn bool) Actions {
	name, tree := v.Name, Hooks.Name()
	var as Actions
	selfTrusted := !rd.broken && len(rd.self()) == 0
	x.trigger.actions(&as, name, selfTrusted, selfTrusted || !rd.broken && !rd.Config.DryRunsNeedTrust)
	if v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued {
		as.add("stop", "", name)
	}
	as.toggle(tree, name, turnOn, v.Enabled, v.Trusted, "--resume")
	as.add("logs", tree, name)
	as.add("report", tree, name)
	if x.action.memories() {
		as.add("memories", tree, name)
	}
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		as.add("sign-in", "", name)
	}
	if v.Gaps > 0 {
		if v.CatchingUp == nil {
			as.add("catch-up", tree, name)
		}
		as.add("dismiss", tree, name)
	}
	as.add("edit", tree, name)
	as.add("delete", tree, name)
	return as
}

func (x *Automation) turnOn(a *App) (TurnOn, error) {
	rd := a.held().assess(x)
	if rd.broken {
		return TurnOn{}, rd.Err()
	}
	return x.trigger.turnOn(a, x, rd), nil
}

func (a *App) needsTurnOn(x *Automation, rd Readiness) bool {
	return !rd.broken && (len(rd.untrusted()) > 0 || x.trigger.turnOn(a, x, rd).Resumes)
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	x            *Automation
	id           string
	note         func(func(*runstatus.Run))
	trustCommand said.Text
	inherit      []*os.File
}

type RunResult struct {
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (a *App) Runnables() ([]*Automation, []Broken, error) {
	installations, broken, err := a.installed(Hooks)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*Automation, len(installations))
	for i, x := range installations {
		out[i] = x.(*Automation)
	}
	return out, broken, nil
}

func (a *App) listeners(stream, eventType string) []string {
	all, _, _ := a.Runnables()
	var out []string
	for _, x := range all {
		if on := x.r.On; on != nil && on.Stream == stream && on.Matches(eventType) {
			out = append(out, x.Name())
		}
	}
	return out
}

func (a *App) Runnable(name string) (*Automation, error) {
	x, err := a.find(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*Automation), nil
}

func (a *App) labeledOn(t *trust.Trigger) *hooks.On {
	if t == nil {
		return nil
	}
	on := a.LabeledOn(hooks.On{Stream: t.Stream, Type: t.Type})
	return &on
}

func (a *App) LabeledOn(on hooks.On) hooks.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if found, err := a.FindStream(on.Stream); err == nil {
		on.Label, _ = found.Label(on.Type)
	}
	return on
}

func (a *App) CheckOn(on hooks.On) error {
	found, err := a.FindStream(on.Stream)
	if err != nil || on.Type == "" || found.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the stream %s prints: it declares %s", on.Type, on.Stream, declaredText(found))
}

func ErrFromAFile() error {
	return said.Errorf("a program is added from its file's path (`%s`)", said.Cmd(Hooks.Name(), "create", "<name>", "--from", "<path>"))
}

func (a *App) CreatePrompt(ctx context.Context, w userfiles.Writers, name, file, source string, replace bool) (path string, warning said.Text, err error) {
	if replace {
		if x, err := a.Runnable(name); err == nil && x.Prompt() == nil {
			return "", warning, said.Errorf("%s is a program: it's changed from its file's path (`%s`)", name, said.Cmd(Hooks.Name(), "update", name, "--from", "<path>"))
		}
	}
	parsed, err := read.Hook(name, file, source)
	if err != nil {
		return "", warning, err
	}
	if parsed.Prompt == nil {
		return "", warning, ErrFromAFile()
	}
	return a.writeHook(ctx, w, name, name+prompts.Ext, []byte(source), replace)
}

func (a *App) Add(ctx context.Context, w userfiles.Writers, name, from string, replace bool) (path string, warning said.Text, err error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return "", warning, err
	}
	return a.writeHook(ctx, w, name, from, raw, replace)
}

func (a *App) writeHook(ctx context.Context, w userfiles.Writers, name, from string, raw []byte, replace bool) (path string, warning said.Text, err error) {
	parsed, err := read.Hook(name, from, string(raw))
	if err != nil {
		return "", warning, err
	}
	if p := parsed.Prompt; p != nil {
		if p := a.NoModel(); p != nil {
			return "", warning, p.Err()
		}
		if warning, err = a.checkTools(ctx, &promptAction{p: *p, stored: parsed.Stored}); err != nil {
			return "", warning, err
		}
	}
	if parsed.On != nil {
		if err := a.CheckOn(*parsed.On); err != nil {
			return "", warning, err
		}
	}
	if p := parsed.Program; p != nil {
		if err := a.secretNameFree(Hooks, name, p.Secrets); err != nil {
			return "", warning, err
		}
	}
	section := parsed.Stored.Section
	defs := parsed.Settings(settingKey(section, name, ""))
	if was := a.SectionOf(name); replace && was != "" && was != section {
		if err := a.setEnabled(section, name, defs, false); err != nil {
			return "", warning, err
		}
	}
	path, err = add(a, section, name, defs, replace, func() (string, error) {
		return w.Hooks.Write(a.Layout.Automations(), name, from, raw, replace)
	})
	return path, warning, err
}

func declaredText(s streams.Stream) string {
	parts := make([]string, len(s.Events))
	for i, e := range s.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}

func (x *Automation) On() *hooks.On {
	t := x.trigger.approval()
	if t == nil {
		return nil
	}
	return &hooks.On{Stream: t.Stream, Type: t.Type}
}
