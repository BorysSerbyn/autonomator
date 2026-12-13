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

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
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
	inspect(ctx context.Context, a *App, x *Hook, v *HookFacts)
}

var slept = sysenv.Slept

type Hook struct {
	r       hooks.Hook
	store   *hookStore
	trigger trigger
	action  action
}

func hookOf(r hooks.Hook, s *hookStore, set *prompts.Set) *Hook {
	x := &Hook{r: r, store: s, trigger: onSchedule{}}
	if r.On != nil {
		x.trigger = &onEvents{name: r.Name, on: *r.On, batch: r.Batch}
	}
	if r.Prompt != nil {
		if set == nil {
			set = &prompts.Set{Partials: map[string]string{}}
		}
		x.action = &promptAction{p: *r.Prompt, set: set, owner: s}
	} else {
		x.action = &program{p: *r.Program, owner: s}
	}
	return x
}

func (x *Hook) Name() string                 { return x.r.Name }
func (x *Hook) Path() string                 { return x.r.Path }
func (x *Hook) Description() string          { return x.r.Description }
func (x *Hook) Source() string               { return x.r.Source }
func (x *Hook) Settings() []settings.Setting { return x.r.Settings(x.key("")) }
func (x *Hook) Store() Store                 { return x.store }
func (x *Hook) Called() string               { return x.action.called() }

func (x *Hook) secrets() []programs.Secret { return x.action.secrets() }

func (x *Hook) Prompt() *prompts.Prompt { p, _ := x.action.prompt(); return p }

func (x *Hook) Program() *programs.Program { return x.action.program() }

func (x *Hook) key(field string) string { return x.store.Key(x.Name(), field) }

func (x *Hook) problems(a *App, action []node) (stopping, failing []problem.Problem) {
	stopping = x.action.problems(a)
	if p := conflictIn(action); p != nil {
		stopping = append(stopping, *p)
	}
	more, failing := x.trigger.problems(a)
	return append(stopping, more...), failing
}

func (x *Hook) Dependencies(a *App) Dependencies {
	return append(x.action.dependencies(a), x.trigger.dependencies()...)
}

func (x *Hook) walk(a *App) (all, action []node) {
	return x.Dependencies(a).walk(a), x.action.dependencies(a).walk(a)
}

func (x *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := x.action.approval(a)
	ap.Trigger = x.trigger.approval()
	return ap, err
}

func (x *Hook) WriteWarning(writes []string) string { return x.trigger.writeWarning(writes) }

func (x *Hook) View(a *App, status *runstatus.Status, now time.Time) HookFacts {
	return x.view(a, a.Assess(x), status, now)
}

func (x *Hook) view(a *App, rd Readiness, status *runstatus.Status, now time.Time) HookFacts {
	st := x.trigger.standing(a, x, rd, now)
	v := HookFacts{Entry: st.entry.After(status.Entry(x.Name()), true, true, now), Called: x.action.called(), Path: x.Path(),
		Description: x.Description(), Tools: []string{}, BuiltinTools: []string{}, Dependencies: a.dependencyRows(rd.all, rd.untrusted)}
	v.Untrusted = rd.untrustedText()
	v.Trusted = rd.trusted()
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	v.EachRunText = "Replaces the last"
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
		v.EachRunText = "Stands on its own (gaps within " + v.CatchUpWindow + ")"
	}
	x.action.describe(a, &v)
	x.trigger.describe(a, &v, rd, now)
	if v.Staleness != "" {
		v.StalenessText = "Runs up to " + v.Staleness + " late"
	}
	if v.Rate > 0 {
		v.RateText = fmt.Sprintf("At most %d runs an hour", v.Rate)
	}
	v.WontRun = wontRun(v.Dependencies)
	v.Actions = x.actions(v, rd, a.needsTurnOn(x, rd))
	return v
}

func (x *Hook) CheckedView(ctx context.Context, a *App, status *runstatus.Status, now time.Time) HookFacts {
	rd := a.Assess(x)
	rd.Check(ctx, a, x)
	v := x.view(a, rd, status, now)
	v.CheckedTools, v.Warnings = rd.Tools, rd.Warnings
	return v
}

func (x *Hook) entry(rd Readiness) runstatus.Entry {
	e := runstatus.Entry{Name: x.Name(), Shown: x.store.shown, Enabled: rd.broken || rd.Config.Enabled, TurnOn: rd.onlyTrust()}
	for _, p := range rd.Problems {
		e.Problems = append(e.Problems, x.problemOf(p))
	}
	for _, p := range rd.self {
		e.Problems = append(e.Problems, runstatus.Problem{Text: p.Text(), Fix: p.Fix, Untrusted: true})
	}
	return e
}

func (x *Hook) problemOf(p problem.Problem) runstatus.Problem {
	if t := x.trigger.approval(); t != nil && slices.Equal(p.By, []problem.Named{Stream{t.Stream}}) {
		return runstatus.Problem{Text: t.Stream + " " + p.What, Fix: p.Fix, Stream: t.Stream}
	}
	return runstatus.Problem{Text: p.Text(), Fix: p.Fix}
}

func (x *Hook) actions(v HookFacts, rd Readiness, turnOn bool) Actions {
	name, tree := v.Name, said.Tree
	var as Actions
	selfTrusted := !rd.broken && len(rd.self) == 0
	x.trigger.actions(&as, name, selfTrusted, selfTrusted || !rd.broken && !rd.Config.DryRunsNeedTrust)
	if v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued {
		as.add("stop", "stop", name)
	}
	as.toggle(tree, name, turnOn, v.Enabled, v.Trusted, "--resume")
	as.add("logs", tree, "logs", name)
	as.add("report", tree, "report", name)
	if x.action.memories() {
		as.add("memories", "memory", "list", "--"+said.ClockNoun, name)
	}
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		as.add("sign-in", "auth", "login", name)
	}
	if v.Gaps > 0 {
		if v.CatchingUp == nil {
			as.add("catch-up", tree, "catch-up", name)
		}
		as.add("dismiss", tree, "dismiss", name)
	}
	as.add("edit", tree, "update", name)
	as.add("delete", tree, "delete", name)
	return as
}

func (x *Hook) turnOn(a *App) (TurnOn, error) {
	rd := a.Assess(x)
	if rd.broken {
		return TurnOn{}, rd.Err()
	}
	return x.trigger.turnOn(a, x, rd), nil
}

func (a *App) needsTurnOn(x *Hook, rd Readiness) bool {
	return !rd.broken && (!rd.trusted() || x.trigger.turnOn(a, x, rd).Resumes)
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	x            *Hook
	id           string
	note         func(func(*runstatus.Run))
	trustCommand string
	inherit      []*os.File
}

type RunResult struct {
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (a *App) Runnables() ([]*Hook, []Broken, error) { return a.RunnablesIn(Clocked, Hooks) }

func (a *App) RunnablesIn(stores ...Store) ([]*Hook, []Broken, error) {
	var out []*Hook
	var broken []Broken
	for _, s := range stores {
		installations, b, err := a.installed(s)
		if err != nil {
			return nil, nil, err
		}
		for _, x := range installations {
			out = append(out, x.(*Hook))
		}
		broken = append(broken, b...)
	}
	slices.SortFunc(out, func(x, y *Hook) int { return strings.Compare(x.Name(), y.Name()) })
	slices.SortFunc(broken, func(x, y Broken) int { return strings.Compare(x.Name, y.Name) })
	return out, broken, nil
}

func (a *App) Runnable(name string) (*Hook, error) {
	return a.RunnableIn(storeNamed(a.Layout, name), name)
}

func (a *App) RunnableIn(s Store, name string) (*Hook, error) {
	x, err := a.find(s, name)
	if err != nil {
		return nil, err
	}
	return x.(*Hook), nil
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
	return errors.New("a program is added from its file's path, in a terminal (`" + product.Command + " " + said.Tree + " create <name> --from <path>`)")
}

func (a *App) CreatePrompt(ctx context.Context, name, file, source string, replace, typed bool) (r hooks.Hook, warning string, err error) {
	if replace {
		if x, err := a.Runnable(name); err == nil && x.Prompt() == nil {
			return r, "", fmt.Errorf("%s is a program: it's changed from its file's path, in a terminal (`%s %s update %s --from <path>`)",
				name, product.Command, said.Tree, name)
		}
	}
	parsed, err := hookFiles.Parse(name, file, source)
	if err != nil {
		return r, "", err
	}
	if parsed.Prompt == nil {
		return r, "", ErrFromAFile()
	}
	if typed && (parsed.On != nil || a.onEvents(name)) {
		return r, "", ErrOnEventsFromAFile()
	}
	return a.writeHook(ctx, name, name+prompts.Ext, []byte(source), replace)
}

func (a *App) onEvents(name string) bool {
	x, err := a.Runnable(name)
	return err == nil && x.On() != nil
}

func (a *App) Add(ctx context.Context, name, from string, replace bool) (r hooks.Hook, warning string, err error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return r, "", err
	}
	return a.writeHook(ctx, name, from, raw, replace)
}

func (a *App) writeHook(ctx context.Context, name, from string, raw []byte, replace bool) (r hooks.Hook, warning string, err error) {
	parsed, err := hookFiles.Parse(name, from, string(raw))
	if err != nil {
		return r, "", err
	}
	if p := parsed.Prompt; p != nil {
		if p := a.NoModel(); p != nil {
			return r, "", p.Err()
		}
		if warning, err = a.checkTools(ctx, &promptAction{p: *p, owner: storeFor(parsed)}); err != nil {
			return r, warning, err
		}
	}
	if parsed.On != nil {
		if err := a.CheckOn(*parsed.On); err != nil {
			return r, warning, err
		}
	}
	s := storeFor(parsed)
	if replace {
		if x, err := a.Runnable(name); err == nil && x.store != s {
			return r, warning, fmt.Errorf("%s is %s, and this is %s: delete it first, then add this", name,
				x.trigger.called(x.action.called()), s.noun)
		}
	}
	if p := parsed.Program; p != nil {
		if err := a.secretNameFree(s, name, p.Secrets); err != nil {
			return r, warning, err
		}
	}
	r, err = add(a, s, name, parsed.Settings(s.Key(name, "")), replace, func() (hooks.Hook, error) {
		return s.Files(a.Layout).Write(name, from, raw, replace)
	})
	return r, warning, err
}

func declaredText(s streams.Stream) string {
	parts := make([]string, len(s.Events))
	for i, e := range s.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}

func (x *Hook) On() *hooks.On {
	t := x.trigger.approval()
	if t == nil {
		return nil
	}
	return &hooks.On{Stream: t.Stream, Type: t.Type}
}
