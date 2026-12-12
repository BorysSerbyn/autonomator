package engine

import (
	"context"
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
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type action interface {
	Kind() Kind
	approval(a *App) (trust.Approval, error)
	dependencies(a *App) Dependencies
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *Readiness)
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*routines.Routine, *routines.Set)
	program() *programs.Program
	undeclaredOutcome() bool
}

var slept = sysenv.Slept

type Hook struct {
	file
	trigger trigger
	action  action
}

func routineOf(x interface {
	file
	action
}) *Hook {
	return &Hook{file: x, trigger: onSchedule{}, action: x}
}

func hookOf(h hooks.Hook, set *routines.Set) *Hook {
	t := &onEvents{h: h}
	x := &Hook{file: t, trigger: t}
	if h.Prompt != nil {
		if set == nil {
			set = &routines.Set{Partials: map[string]string{}}
		}
		x.action = &llmRoutine{r: *h.Prompt, set: set}
	} else {
		x.action = &program{p: *h.Program}
	}
	return x
}

func init() {
	hookStore.load = folderLoad(hookStore, hooks.In, func(l Layout) func(hooks.Hook) Installation {
		partials, err := routines.Load(l.Routines())
		if err != nil {
			partials = nil
		}
		return func(h hooks.Hook) Installation { return hookOf(h, partials) }
	})
	hookStore.add = func(a *App, name, from string, replace bool) (string, error) {
		h, err := a.AddHook(name, from, replace)
		return h.Path, err
	}
}

func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) IsHook() bool { return hookGroup(h.Store().Group) }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

func (h *Hook) Program() *programs.Program { return h.action.program() }

func (h *Hook) subject() subject { return subjectOf(h.Store(), h.Name(), h.Kind()) }

func (h *Hook) key(field string) string { return h.Store().Key(h.Name(), field) }

func (h *Hook) problems(a *App, action []node) []problem.Problem {
	ps := h.action.problems(a)
	if p := conflictIn(action); p != nil {
		ps = append(ps, *p)
	}
	return append(ps, h.trigger.problems(a, true)...)
}

func (h *Hook) View() DependentView { return viewOf(h) }

func (h *Hook) Dependencies(a *App) Dependencies {
	return append(h.action.dependencies(a), h.trigger.dependencies()...)
}

func (h *Hook) walk(a *App) (all, action []node) {
	all = h.Dependencies(a).walk(a)
	end := len(all)
	for _, d := range h.trigger.dependencies() {
		end = min(end, slices.IndexFunc(all, func(n node) bool { return n.row == d }))
	}
	return all, all[:end]
}

func (h *Hook) aboutStream(p problem.Problem) string {
	if t := h.trigger.approval(); t != nil {
		return p.About(Stream{t.Stream}.View())
	}
	return ""
}

func (h *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	ap.Trigger = h.trigger.approval()
	return ap, err
}

func (h *Hook) WriteWarning(writes []string) string { return h.trigger.writeWarning(writes) }

type TurnOn struct {
	Resumes   bool
	Ask, Done string
}

func (a *App) TurnOn(x *Hook, c RunConfig) TurnOn {
	t, _ := x.trigger.turnOn(a, x, c)
	return TurnOn{Resumes: t.resumes, Ask: t.ask, Done: t.done}
}

func (a *App) NeedsTurnOn(x *Hook) bool { return a.needsTurnOn(x, x.Dependencies(a).walk(a)) }

func (a *App) needsTurnOn(x *Hook, all []node) bool {
	if why, err := a.Untrusted(x); err != nil || why != "" || len(untrustedIn(a, all)) > 0 {
		return true
	}
	c, err := a.RunConfig(x)
	if err != nil {
		return true
	}
	t, _ := x.trigger.turnOn(a, x, c)
	return t.needed
}

func untrustedDependency(ps []problem.Problem) string {
	if i := slices.IndexFunc(ps, func(p problem.Problem) bool { return p.Untrusted != "" }); i >= 0 {
		return ps[i].Text
	}
	return ""
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	subject      subject
	id           string
	note         func(func(*runstatus.Run))
	trustCommand string
	inherit      []*os.File
}

type RunResult struct {
	Kind    Kind
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (a *App) All(kinds ...Kind) ([]*Hook, []Broken, error) {
	installations, broken, err := a.group(GroupRoutines)
	all := as[*Hook](installations)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x *Hook) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

func (a *App) Find(name string) (*Hook, error) { return a.FindIn(GroupRoutines, name) }

func (a *App) FindHook(name string) (*Hook, error) { return a.FindIn(GroupHooks, name) }

func (a *App) FindIn(group, name string) (*Hook, error) { return findAs[*Hook](a, group, name) }

func (a *App) Hooks() ([]*Hook, []Broken, error) {
	installations, broken, err := a.group(GroupHooks)
	return as[*Hook](installations), broken, err
}

func (a *App) FindAny(name string) (*Hook, error) {
	g := GroupRoutines
	if hookStore.Exists(a.Layout, name) {
		g = GroupHooks
	}
	return a.FindIn(g, name)
}

func (a *App) runnables() ([]*Hook, error) {
	var out []*Hook
	for _, g := range runGroups {
		installations, _, err := a.group(g)
		if err != nil {
			return nil, err
		}
		out = append(out, as[*Hook](installations)...)
	}
	return out, nil
}

func (a *App) HooksOn() map[string][]hooks.Hook {
	all, _, _ := a.Hooks()
	out := map[string][]hooks.Hook{}
	for _, x := range all {
		if t := x.trigger.approval(); t != nil {
			out[t.Stream] = append(out[t.Stream], hooks.Hook{Name: x.Name(), On: hooks.On{Stream: t.Stream, Type: t.Type}, Batch: t.Batch})
		}
	}
	return out
}

func (a *App) LabeledOn(on hooks.On) hooks.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if w, err := a.FindStream(on.Stream); err == nil {
		on.Label, _ = w.Label(on.Type)
	}
	return on
}

func (a *App) CheckOn(on hooks.On) error {
	w, err := a.FindStream(on.Stream)
	if err != nil || on.Type == "" || w.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the stream %s prints: it declares %s", on.Type, on.Stream, declaredText(w))
}

func (a *App) AddHook(name, from string, replace bool) (hooks.Hook, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return hooks.Hook{}, err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil {
		return hooks.Hook{}, err
	}
	if p := a.NoModel(); p != nil && parsed.Prompt != nil {
		return hooks.Hook{}, p.Err()
	}
	if err := a.CheckOn(parsed.On); err != nil {
		return hooks.Hook{}, err
	}
	if parsed.Program != nil {
		if err := a.secretNameFree(name, hookStore.Noun, parsed.Program.Secrets); err != nil {
			return hooks.Hook{}, err
		}
	}
	return add(a, hookStore, hooks.In(a.Layout.Hooks()), name, from, replace, parsed.Settings())
}

func (a *App) CheckHookTools(ctx context.Context, name, from string) (warning string, err error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return "", err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil || parsed.Prompt == nil {
		return "", err
	}
	return a.checkTools(ctx, *parsed.Prompt)
}

func declaredText(w streams.Stream) string {
	parts := make([]string, len(w.Events))
	for i, e := range w.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
