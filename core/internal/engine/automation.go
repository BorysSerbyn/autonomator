package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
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
	Memories   memory.List
	Config     RunConfig
	Approval   trust.Approval
	BadSetting error
}

func (x *automationDefinition) Store() Store               { return Hooks }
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
	t := turnOnOf(a, x.Definition, rd)
	t.Unfit = rd.unfit
	return t, nil
}

func (n *automation) settled(def *automationDefinition) *automationDefinition {
	now := *def
	now.Config, now.BadSetting = n.g.app.runConfig(def.Definition, n.chosen())
	if now.Prompt != nil {
		now.Memories = slices.Clone(n.remembered())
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

func runDependencies(d automations.Definition) Dependencies {
	return append(actionDependencies(d), whatItReliesOn(d)...)
}

func dependenciesOf(a *App, d automations.Definition) Dependencies {
	return append(runDependencies(d), triggerDependencies(a, d)...)
}

func (n *automation) fileProblems(def *automationDefinition, folder *folderRead, hangs bool) []problem.Problem {
	var own []problem.Problem
	d, c := def.Definition, def.Config
	p := n.folderProblemIn(def, folder)
	if hangs && def.hasAFolder() {
		p = n.folderHangs(def, folder)
	}
	if p != nil {
		own = append(own, *p)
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

func (c *Client) HookView(name string) (HookFacts, error) {
	return answered[HookFacts](c, &hookAsked{Name: name})
}

func (c *Client) ShownHook(name string) (HookFacts, error) {
	return answered[HookFacts](c, &hookAsked{Name: name, Shown: true})
}

func (q *hookAsked) answer(_ context.Context, g *graph) (any, error) {
	rd, err := g.readAndAssessed(q.Name)
	if err != nil {
		return HookFacts{}, err
	}
	row, err := outputNow(g, rd.node.row)
	if err != nil {
		return HookFacts{}, err
	}
	if row.is == nil {
		return HookFacts{}, said.Errorf("no %s %q", said.NounOf(""), q.Name)
	}
	v := *row.is
	g.asOfNow(v.Dependencies)
	if q.Shown {
		v.PingURL, v.Source = g.app.pingURL(rd.node), rd.def.Source()
		if its := lineTo[aToDoList](rd.node); its != nil {
			v.GapList = its.openGaps(time.Now())
		}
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

func (n *automation) asRow(is *statustree.Status, why *unloaded, needs []dependsOn, grey bool) row[HookFacts] {
	rd := is.Shows.(automationShown).readiness(is)
	if rd.def == nil {
		return row[HookFacts]{broken: n.brokenAs(why)}
	}
	r := row[HookFacts]{is: rd.view(needs)}
	if rd.broken() {
		r.is.Warnings = append(r.is.Warnings, rd.wrong.What.String())
	}
	if grey {
		r.is.Health, r.is.Node = runstatus.HealthNone, statustree.NotCheckedYet(r.is.Node)
	}
	if def := rd.shown.set.runnable(); def != nil {
		r.hears = def.On
	}
	return r
}

func (rd readiness) view(needs []dependsOn) *HookFacts {
	def, offered := rd.def, statustree.Offered(rd.is.Below)
	d := def.Definition
	v := HookFacts{Entry: rd.entry(), Node: rd.is.Describe(), FileFacts: fileFacts(d.File), Called: calledOf(d), Tools: []string{}, BuiltinTools: []string{}}
	v.Dependencies, v.Trusted, v.Unmet = dependencyRows(needs, rd.untrusted...), len(rd.untrusted) == 0, statustree.WhatStops(rd.is.Below...).Said()
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
	}
	if d.Prompt != nil {
		describePrompt(def, &v, offered)
	} else {
		v.Program = programView(needs, Hooks, d.Name(), *d.Program)
	}
	describeTrigger(d, &v, rd, offered)
	v.PausedBelow, _ = statustree.Paused(rd.is.Below...)
	v.Actions = actions(d, v, rd)
	return &v
}

func actions(d automations.Definition, v HookFacts, rd readiness) Offers {
	name, tree := v.Name, Hooks.Name()
	var as Offers
	if rd.shown.set.gone {
		as.add("stop", "", name)
		as.add("logs", tree, name)
		as.add("report", tree, name)
		return as
	}
	selfTrusted := !rd.broken() && rd.shown.set.untrusted == nil
	offerRuns(&as, d, selfTrusted, selfTrusted || !rd.broken() && !rd.Config.DryRunsNeedTrust)
	going := v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued
	if going {
		as.add("stop", "", name)
	}
	as.toggle(tree, name, rd.needsTurnOn(), v.Enabled, v.Trusted, "--resume")
	if i := slices.IndexFunc(as, func(a Offer) bool { return a.Name == "turn-on" }); i >= 0 && len(v.PausedBelow) > 0 {
		as[i].Review = true
		as.add("turn-on-all", tree, name, "--resume-all").Review = true
	}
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

func (rd readiness) needsTurnOn() bool {
	return !rd.broken() && (len(rd.untrusted) > 0 || rd.resumes())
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
	tell     func(Notification) error
}

func carryOut(ctx context.Context, a *App, rc runContext) error {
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

func (c *Client) CreatePrompt(ctx context.Context, name, file, source string, replace bool) (Defined, error) {
	if replace {
		if v, err := c.HookView(name); err == nil && v.Program != nil {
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
	return requested[Defined](ctx, c, &defineAct{Store: Hooks.Name(), Name: name, From: name + prompts.Ext, Text: source, howDefined: howDefined{Replace: replace}}, io.Discard)
}

func (a *App) writeHook(ctx context.Context, parsed automations.Definition, staged string, replace bool) (warning said.Text, err error) {
	name := parsed.Name()
	if err := a.checkCircle(parsed); err != nil {
		return warning, err
	}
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
	_, err = a.written(ctx, &automationDefinition{Definition: parsed}, staged, replace)
	return warning, err
}

func declaredText(es streams.Events) string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
