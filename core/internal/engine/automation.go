package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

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

type action interface {
	approval(a *App) (trust.Approval, error)
	dependencies(a *App) Dependencies
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *readiness)
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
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
	automations.Definition
	trigger trigger
	action  action
}

func automationOf(r automations.Definition, set *prompts.Set) *Automation {
	x := &Automation{Definition: r, trigger: onSchedule{}}
	if r.On != nil {
		x.trigger = &onEvents{name: r.Name(), on: *r.On, expect: r.Expect, batch: r.Batch}
	}
	if r.Prompt != nil {
		if set == nil {
			set = &prompts.Set{Partials: map[string]string{}}
		}
		x.action = &promptAction{d: &x.Definition, set: set}
	} else {
		x.action = &program{d: &x.Definition}
	}
	return x
}

func (x *Automation) Target() runstatus.Target {
	return runstatus.Target{Hook: x.Name(), Section: x.Section()}.Aimed("")
}
func (x *Automation) Store() Store            { return Hooks }
func (x *Automation) Section() string         { return x.Stored.Section }
func (x *Automation) secretPrefix() string    { return x.Stored.Secret }
func (x *Automation) dataDir(l Layout) string { return l.in(x.Stored.Data, x.Name()) }
func (x *Automation) Called() string          { return x.action.called() }

func (x *Automation) secrets() []programs.Secret { return x.action.secrets() }

func (x *Automation) key(field string) string { return settingKey(x.Section(), x.Name(), field) }

func (x *Automation) problems(a *App, action []need, c RunConfig) []problem.Problem {
	var out []problem.Problem
	own := x.action.problems(a)
	if err := c.Schedule.Check(); c.Schedule != "" && err != nil {
		own = append(own, problem.Problem{What: said.TextOf(err), Severity: problem.Error})
	}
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

func (x *Automation) dependencies(a *App) Dependencies {
	return append(x.action.dependencies(a), x.trigger.dependencies(a)...)
}

func (x *Automation) needs(a *App) Dependencies {
	return append(x.dependencies(a), x.action.dependencies(a)...)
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
	all, _, err := a.Runnables()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := []HookFacts{}
	for _, x := range all {
		if len(q.Names) > 0 && !slices.Contains(q.Names, x.Name()) {
			continue
		}
		rd, err := g.assess(x.Name())
		if err != nil {
			return nil, err
		}
		if q.Check {
			rd.Check(ctx, a, x)
		}
		v := x.view(a, rd, now)
		if q.Check {
			v.CheckedTools = rd.Tools
		}
		if q.Shown {
			v.PingURL = a.pingURL(rd.node)
		}
		out = append(out, v)
	}
	return out, nil
}

func (x *Automation) view(a *App, rd readiness, now time.Time) HookFacts {
	v := HookFacts{Entry: rd.entry(now), FileFacts: fileFacts(x.File), Called: x.action.called(), Tools: []string{}, BuiltinTools: []string{}}
	v.Dependencies, v.Trusted, v.Unmet = a.dependencyRows(needsBelow(rd.node), rd.untrusted...), len(rd.untrusted) == 0, unmetWhats(rd.tree.Unmet(rd.node.Below()))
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

func (x *Automation) actions(v HookFacts, rd readiness, turnOn bool) Offers {
	name, tree := v.Name, Hooks.Name()
	var as Offers
	selfTrusted := !rd.broken() && rd.node.review().Trusted
	x.trigger.actions(&as, name, selfTrusted, selfTrusted || !rd.broken() && !rd.Config.DryRunsNeedTrust)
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
	rd, err := a.graph.assess(x.Name())
	if err != nil {
		return TurnOn{}, err
	}
	if rd.broken() {
		return TurnOn{}, rd.Err()
	}
	return x.trigger.turnOn(a, x, rd), nil
}

func (a *App) needsTurnOn(x *Automation, rd readiness) bool {
	return !rd.broken() && (len(rd.untrusted) > 0 || x.trigger.turnOn(a, x, rd).Resumes)
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	extra        string
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	x            *Automation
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
	evs, err := rc.x.trigger.events(rc.occ)
	if err != nil {
		return err
	}
	rc.events = evs
	res, err := rc.x.action.run(ctx, a, rc)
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

func (a *App) Runnables() ([]*Automation, []installation.Broken, error) {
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

func (a *App) Runnable(name string) (*Automation, error) {
	x, err := a.find(Hooks, name)
	if err != nil {
		return nil, err
	}
	return x.(*Automation), nil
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
		if x, err := a.Runnable(name); err == nil && x.Prompt == nil {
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
		if warning, err = a.checkTools(ctx, &promptAction{d: &parsed}); err != nil {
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
