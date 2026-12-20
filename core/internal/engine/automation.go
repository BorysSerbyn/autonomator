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
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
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

var slept = sysenv.Slept

type automationInstallation struct{ automations.Definition }

func (x *automationInstallation) Store() Store               { return Hooks }
func (x *automationInstallation) Section() string            { return x.Stored.Section }
func (x *automationInstallation) secretPrefix() string       { return x.Stored.Secret }
func (x *automationInstallation) secrets() []programs.Secret { return secretsOf(x.Definition) }
func (x *automationInstallation) needs(a *App) Dependencies  { return dependenciesOf(a, x.Definition) }

func (x *automationInstallation) approval(a *App) (trust.Approval, error) {
	ap, err := actionApproval(a, x.Definition)
	ap.Trigger = triggerApproval(x.Definition)
	return ap, err
}

func (x *automationInstallation) turnOn(a *App) (TurnOn, error) {
	rd, err := a.graph.assess(x.Name())
	if err != nil {
		return TurnOn{}, err
	}
	if rd.broken() {
		return TurnOn{}, rd.Err()
	}
	return turnOnOf(a, x.Definition, rd), nil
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

func actionDependencies(a *App, d automations.Definition) Dependencies {
	if d.Prompt != nil {
		return pluginDependencies(a, *d.Prompt)
	}
	return programDependencies(d.Name(), *d.Program)
}

func dependenciesOf(a *App, d automations.Definition) Dependencies {
	return append(actionDependencies(a, d), triggerDependencies(a, d)...)
}

func actionApproval(a *App, d automations.Definition) (trust.Approval, error) {
	if d.Prompt != nil {
		return promptApproval(a, d)
	}
	return programApproval(d)
}

func fileProblems(a *App, d automations.Definition, action []need, c RunConfig) []problem.Problem {
	var own []problem.Problem
	if d.Prompt != nil {
		own = promptProblems(a, d)
	}
	if err := c.Schedule.Check(); c.Schedule != "" && err != nil {
		own = append(own, problem.Problem{What: said.TextOf(err), Severity: problem.Error})
	}
	if p := conflictIn(action); p != nil {
		own = append(own, *p)
	}
	own = append(own, triggerProblems(a, d)...)
	if d.Prompt != nil && !d.Prompt.Outcome.Declared() {
		own = append(own, problem.Problem{What: said.T(prompts.ErrNoOutcome.Error() +
			"; until it does, it can report only done or failed, told nothing of what done means"), Severity: problem.Attention})
	}
	for i := range own {
		own[i].What = said.T(d.Name()+": ", own[i].What)
	}
	return own
}

type hooksAsked struct {
	Names []string
	Check bool
	Shown bool
}

func (a *App) HookViews(names ...string) ([]HookFacts, error) {
	return answered[[]HookFacts](a, &hooksAsked{Names: names})
}

func (a *App) ShownHook(name string) (HookFacts, error) {
	vs, err := answered[[]HookFacts](a, &hooksAsked{Names: []string{name}, Shown: true})
	if err == nil && len(vs) == 0 {
		err = fmt.Errorf("%s isn't installed", name)
	}
	if err != nil {
		return HookFacts{}, err
	}
	return vs[0], nil
}

func (q *hooksAsked) answer(ctx context.Context, g *graph) (any, error) {
	a := g.app
	names := q.Names
	if len(names) == 0 {
		all, _, err := a.readAutomations()
		if err != nil {
			return nil, err
		}
		for _, d := range all {
			names = append(names, d.Name())
		}
	}
	now := time.Now()
	out := []HookFacts{}
	for _, name := range names {
		d, err := a.readAutomation(name)
		if err != nil {
			return nil, err
		}
		rd, err := g.assess(name)
		if err != nil {
			return nil, err
		}
		if q.Check {
			rd.Check(ctx, a, d)
		}
		v := view(a, d, rd, now)
		if q.Check {
			v.CheckedTools, v.Warnings = rd.Tools, append(v.Warnings, a.leftBehind(d)...)
		} else if rd.broken() {
			v.Warnings = append(v.Warnings, rd.def.broken.What.String())
		}
		if q.Shown {
			v.PingURL, v.Source, v.GapList = a.pingURL(rd.node), d.Source(), rd.node.openGaps(now)
		}
		out = append(out, v)
	}
	return out, nil
}

func view(a *App, d automations.Definition, rd readiness, now time.Time) HookFacts {
	v := HookFacts{Entry: rd.entry(now), FileFacts: fileFacts(d.File), Called: calledOf(d), Tools: []string{}, BuiltinTools: []string{}}
	v.Dependencies, v.Trusted, v.Unmet = a.dependencyRows(needsBelow(rd.node), rd.untrusted...), len(rd.untrusted) == 0, unmetWhats(rd.tree.Unmet(rd.node.Below()))
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
	}
	if d.Prompt != nil {
		describePrompt(a, d, &v)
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
	selfTrusted := !rd.broken() && rd.node.review().Trusted
	offerRuns(&as, d, selfTrusted, selfTrusted || !rd.broken() && !rd.Config.DryRunsNeedTrust)
	if v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued {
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
	as.add("delete", tree, name)
	return as
}

func (a *App) LeftBehind(name string) []string {
	d, err := a.readAutomation(name)
	if err != nil {
		return nil
	}
	return a.leftBehind(d)
}

func (a *App) leftBehind(d automations.Definition) []string {
	now, was := automations.Scheduled, automations.OnEvents
	if d.Stored.Section != now.Section {
		now, was = was, now
	}
	var left []string
	prefix := was.Section + "." + d.Name() + "."
	if keys, _ := (settings.Store{Path: a.Layout.Config()}).RawKeys(); slices.ContainsFunc(keys, func(k string) bool { return strings.HasPrefix(k, prefix) }) {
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
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	extra        string
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	d            automations.Definition
	id           string
	note         func(backend, sessionID string) error
	produced     func(*RunResult) error
	submit       func(Changes) error
	trustCommand said.Text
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
	evs, err := eventsOf(rc.d, rc.occ)
	if err != nil {
		return err
	}
	rc.events = evs
	run := runProgram
	if rc.d.Prompt != nil {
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

func (a *App) Automations() ([]string, []installation.Broken, error) {
	all, broken, err := a.readAutomations()
	names := make([]string, len(all))
	for i, d := range all {
		names[i] = d.Name()
	}
	return names, broken, err
}

func (a *App) CheckListening(name string) error {
	if d, err := a.readAutomation(name); err == nil && d.On != nil {
		return a.CheckOn(*d.On)
	}
	return nil
}

func (a *App) readAutomations() ([]automations.Definition, []installation.Broken, error) {
	installations, broken, err := a.installed(Hooks)
	out := make([]automations.Definition, len(installations))
	for i, x := range installations {
		out[i] = x.(*automationInstallation).Definition
	}
	return out, broken, err
}

func (a *App) readAutomation(name string) (automations.Definition, error) {
	x, err := a.find(Hooks, name)
	if err != nil {
		return automations.Definition{}, err
	}
	return x.(*automationInstallation).Definition, nil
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

func (a *App) CreatePrompt(ctx context.Context, w userfiles.Writers, name, file, source string, replace bool) (path string, warning said.Text, err error) {
	if replace {
		if d, err := a.readAutomation(name); err == nil && d.Prompt == nil {
			return "", warning, said.Errorf("%s is a program: it's changed from its file's path (`%s`)", name, said.Cmd(Hooks.Name(), "update", name, "--from", "<path>"))
		}
	}
	parsed, err := automations.Parse(name, file, source)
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
	parsed, err := automations.Parse(name, from, string(raw))
	if err != nil {
		return "", warning, err
	}
	if p := parsed.Prompt; p != nil {
		if p := a.NoModel(); p != nil {
			return "", warning, p.Err()
		}
		if warning, err = a.checkTools(ctx, parsed); err != nil {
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
	defs := parsed.Settings()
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

func declaredText(es streams.Events) string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
