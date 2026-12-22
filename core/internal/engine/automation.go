package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

var slept = sysenv.Slept

type automationDefinition struct {
	automations.Definition
	Partials   map[string]string
	Config     RunConfig
	Approval   trust.Approval
	BadSetting error
}

func (x *automationDefinition) Store() Store               { return Hooks }
func (x *automationDefinition) Section() string            { return x.Stored.Section }
func (x *automationDefinition) secretPrefix() string       { return x.Stored.Secret }
func (x *automationDefinition) secrets() []programs.Secret { return secretsOf(x.Definition) }

func (x *automationDefinition) executables() map[string]string {
	if x.Program == nil {
		return nil
	}
	return map[string]string{x.Program.Executable: x.Program.Checksum}
}

func (x *automationDefinition) approved() (trust.Approval, error) {
	if x.Prompt != nil {
		return x.Approval, x.BadSetting
	}
	return x.Approval, nil
}

func (x *automationDefinition) turnOn(a *App) (TurnOn, error) {
	rd, err := a.graph.assess(x.Name())
	if err != nil {
		return TurnOn{}, err
	}
	if rd.broken() {
		return TurnOn{}, rd.wrong.Err()
	}
	return turnOnOf(a, x.Definition, rd), nil
}

func (a *App) settled(def *automationDefinition) *automationDefinition {
	now := *def
	now.Config, now.BadSetting = a.runConfig(def.Definition)
	if now.Prompt != nil {
		now.Approval = promptApproval(*now.Prompt, now.Config.LLM)
	} else {
		now.Approval = programApproval(now.Definition)
	}
	now.Approval.Trigger = triggerApproval(now.Definition)
	return &now
}

func calledOf(d automations.Definition) string {
	if d.Prompt != nil {
		return "prompt"
	}
	return "program"
}

func secretsOf(d automations.Definition) []programs.Secret {
	if d.Program != nil {
		return d.Program.Secrets
	}
	return nil
}

func stopGraceOf(d automations.Definition) time.Duration {
	if d.Program != nil {
		return d.Program.StopGrace
	}
	return 0
}

func unusable(a *App, d automations.Definition) *problem.Problem {
	if d.Prompt != nil {
		return a.NoModel()
	}
	return nil
}

func actionDependencies(d automations.Definition) Dependencies {
	if d.Prompt != nil {
		return promptDependencies(*d.Prompt)
	}
	return programDependencies(d.Name(), *d.Program)
}

func dependenciesOf(a *App, d automations.Definition) Dependencies {
	return append(actionDependencies(d), triggerDependencies(a, d)...)
}

func fileProblems(a *App, d automations.Definition, c RunConfig) []problem.Problem {
	var own []problem.Problem
	if d.Prompt != nil {
		own = promptProblems(a, d, *c.LLM)
	}
	if err := c.Schedule.Check(); c.Schedule != "" && err != nil {
		own = append(own, problem.Problem{What: said.TextOf(err), Severity: problem.Error})
	}
	if d.Prompt != nil && !d.Prompt.Outcome.Declared() {
		own = append(own, problem.Problem{What: said.T(prompts.ErrNoOutcome.Error() +
			"; until it does, it can report only done or failed, told nothing of what done means"), Severity: problem.Attention})
	}
	for i := range own {
		own[i].What = said.T(d.Name()+": ", own[i].What)
	}
	return own
}

type hookAsked struct {
	Name  string
	Shown bool
}

func (a *App) HookView(name string) (HookFacts, error) {
	return answered[HookFacts](a, &hookAsked{Name: name})
}

func (a *App) ShownHook(name string) (HookFacts, error) {
	return answered[HookFacts](a, &hookAsked{Name: name, Shown: true})
}

func (q *hookAsked) answer(_ context.Context, g *graph) (any, error) {
	rd, err := g.readAndAssessed(q.Name)
	if err != nil {
		return HookFacts{}, err
	}
	now := time.Now()
	v := viewWarned(g.app, rd, now)
	if q.Shown {
		v.PingURL, v.Source, v.GapList = g.app.pingURL(rd.node), rd.def.Source(), rd.node.openGaps(now)
	}
	return v, nil
}

func (g *graph) readAndAssessed(name string) (readiness, error) {
	if n := g.automation(name); n != nil && n.shown() != nil {
		return n.assess(), nil
	}
	_, err := g.app.readAutomation(name)
	return readiness{}, err
}

type hooksListed struct{}

func (a *App) ListHooks() (Listed[HookFacts], error) {
	return answered[Listed[HookFacts]](a, &hooksListed{})
}

func (*hooksListed) answer(_ context.Context, g *graph) (any, error) {
	now, out := time.Now(), Listed[HookFacts]{Rows: []HookFacts{}}
	for _, n := range installed[*automation](g) {
		if rd := n.assess(); rd.def != nil {
			out.Rows = append(out.Rows, viewWarned(g.app, rd, now))
		} else {
			out.Broken = append(out.Broken, notLoaded(n)...)
		}
	}
	return out, nil
}

func viewWarned(a *App, rd readiness, now time.Time) HookFacts {
	v := view(a, rd, now)
	if rd.broken() {
		v.Warnings = append(v.Warnings, rd.wrong.What.String())
	}
	return v
}

func view(a *App, rd readiness, now time.Time) HookFacts {
	def := rd.def
	d := def.Definition
	v := HookFacts{Entry: rd.entry(now), Node: rd.tree.Describe(rd.node), FileFacts: fileFacts(d.File), Called: calledOf(d), Tools: []string{}, BuiltinTools: []string{}}
	v.Dependencies, v.Trusted, v.Unmet = a.dependencyRows(needsBelow(rd.node), rd.untrusted...), len(rd.untrusted) == 0, unmetWhats(rd.tree.Unmet(rd.node.Below()))
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
	}
	if d.Prompt != nil {
		describePrompt(a, def, &v)
	} else {
		v.Program = programView(a, d.Stored.Secret, d.Name(), *d.Program)
	}
	describeTrigger(a, d, &v, rd)
	v.Actions = actions(d, v, rd, a.needsTurnOn(d, rd))
	return v
}

func actions(d automations.Definition, v HookFacts, rd readiness, turnOn bool) Offers {
	name, tree := v.Name, Hooks.Name()
	var as Offers
	if rd.node.gone() {
		as.add("stop", "", name)
		as.add("logs", tree, name)
		as.add("report", tree, name)
		return as
	}
	selfTrusted := !rd.broken() && rd.node.reviewOf(rd.def).Trusted
	offerRuns(&as, d, selfTrusted, selfTrusted || !rd.broken() && !rd.Config.DryRunsNeedTrust)
	going := v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued
	if going {
		as.add("stop", "", name)
	}
	as.toggle(tree, name, turnOn, v.Enabled, v.Trusted, "--resume")
	as.add("logs", tree, name)
	as.add("report", tree, name)
	if d.Prompt != nil {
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
	if !going {
		as.add("delete", tree, name)
	}
	return as
}

func (a *App) leftBehind(d automations.Definition) []string {
	now, was := automations.Scheduled, automations.OnEvents
	if d.Stored.Section != now.Section {
		now, was = was, now
	}
	var left []string
	prefix := was.Section + "." + d.Name() + "."
	if keys, _ := a.settingsWith(nil).RawKeys(); slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, prefix) }) {
		left = append(left, prefix+"*")
	}
	if data := filepath.Join(a.Layout.Data(), was.Data, d.Name()); pathExists(data) {
		left = append(left, data)
	}
	if len(left) == 0 {
		return nil
	}
	text := fmt.Sprintf("its file's on: keeps its settings under %s.%s.* and its data in %s; %s, from before, are no longer used",
		now.Section, d.Name(), filepath.Join(a.Layout.Data(), now.Data, d.Name()), strings.Join(left, " and "))
	if p := d.Program; p != nil && len(p.Secrets) > 0 {
		text += fmt.Sprintf("; its secrets are now %s/%s/… and need storing again (`%s auth login %s`)", now.Secret, d.Name(), product.Command, d.Name())
	}
	return []string{text}
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (a *App) needsTurnOn(d automations.Definition, rd readiness) bool {
	return !rd.broken() && (len(rd.untrusted) > 0 || turnOnOf(a, d, rd).Resumes)
}

type runContext struct {
	occ      occurrence.Actual
	started  time.Time
	dryRun   bool
	extra    string
	log      io.Writer
	events   []occurrence.Observed
	def      *automationDefinition
	id       string
	note     func(backend, sessionID string) error
	produced func(*RunResult) error
	submit   func(Changes) error
}

type givesItsRun interface {
	context(submit func(Changes) error) runContext
}

func carryOut(ctx context.Context, a *App, d dispatch.Due, submit func(Changes) error) error {
	r, ok := d.Run.(givesItsRun)
	if !ok {
		return fmt.Errorf("%s runs only when the daemon lets it through", d.Hook())
	}
	rc := r.context(submit)
	evs, err := eventsOf(rc.def.Definition, rc.occ)
	if err != nil {
		return err
	}
	rc.events = evs
	run := runProgram
	if rc.def.Prompt != nil {
		run = runPrompt
	}
	res, err := run(ctx, a, rc)
	if res != nil {
		err = errors.Join(err, rc.produced(res))
	}
	return err
}

type RunResult struct {
	ID      string
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (n *automation) checkListening() error {
	if def := n.definition.Load(); def != nil && def.On != nil {
		return n.g.app.CheckOn(*def.On)
	}
	return nil
}

func (a *App) readAutomation(name string) (*automationDefinition, error) {
	x, err := a.find(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*automationDefinition), nil
}

func (a *App) labeledOn(t *trust.Trigger) *automations.On {
	if t == nil {
		return nil
	}
	on := a.LabeledOn(automations.On{Stream: t.Stream, Type: t.Type})
	return &on
}

func (a *App) LabeledOn(on automations.On) automations.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if found, err := a.heardEvents(on.Stream); err == nil {
		on.Label, _ = found.Label(on.Type)
	}
	return on
}

func (a *App) CheckOn(on automations.On) error {
	found, err := a.heardEvents(on.Stream)
	if err != nil || on.Type == "" || found.Prints(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the stream %s prints: it declares %s", on.Type, on.Stream, declaredText(found))
}

func ErrFromAFile() error {
	return said.Errorf("a program is added from its file's path (`%s`)", said.Cmd(Hooks.Name(), "create", "<name>", "--from", "<path>"))
}

func (a *App) CreatePrompt(ctx context.Context, name, file, source string, replace bool) (Defined, error) {
	if replace {
		if v, err := a.HookView(name); err == nil && v.Program != nil {
			return Defined{}, said.Errorf("%s is a program: it's changed from its file's path (`%s`)", name, said.Cmd(Hooks.Name(), "update", name, "--from", "<path>"))
		}
	}
	parsed, err := automations.Parse(name, file, source)
	if err != nil {
		return Defined{}, err
	}
	if parsed.Prompt == nil {
		return Defined{}, ErrFromAFile()
	}
	return a.define(ctx, Hooks, name, name+prompts.Ext, source, replace)
}

func (a *App) Add(ctx context.Context, s Store, name, from string, replace bool) (Defined, error) {
	return a.define(ctx, s, name, from, "", replace)
}

func (a *App) writeHook(ctx context.Context, parsed automations.Definition, staged string, replace bool) (warning said.Text, err error) {
	name := parsed.Name()
	if p := parsed.Prompt; p != nil {
		if p := a.NoModel(); p != nil {
			return warning, p.Err()
		}
		if warning, err = a.checkTools(ctx, parsed); err != nil {
			return warning, err
		}
	}
	if parsed.On != nil {
		if err := a.CheckOn(*parsed.On); err != nil {
			return warning, err
		}
	}
	if p := parsed.Program; p != nil {
		if err := a.secretNameFree(Hooks, name, p.Secrets); err != nil {
			return warning, err
		}
	}
	was, _ := a.readAutomation(name)
	moved := was != nil && was.Section() != parsed.Stored.Section
	return warning, a.written(&automationDefinition{Definition: parsed}, staged, replace, !replace || moved)
}

func declaredText(es streams.Events) string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
