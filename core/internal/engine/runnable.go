package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type Kind string

const (
	KindLLM     Kind = "llm"
	KindProgram Kind = "program"
)

var Kinds = []Kind{KindLLM, KindProgram}

func (k Kind) Written() string {
	if k == KindLLM {
		return ""
	}
	return string(k)
}

func ParseKind(s string) (Kind, error) {
	if s == "" {
		return KindLLM, nil
	}
	for _, k := range Kinds {
		if Kind(s) == k {
			return k, nil
		}
	}
	return "", fmt.Errorf("unknown kind %q: llm or program", s)
}

type action interface {
	Kind() Kind
	approval(a *App) (trust.Approval, error)
	needs(a *App) []need
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []Problem
	check(ctx context.Context, a *App, rd *Readiness)
	reaches(a *App) []string
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*routines.Routine, *routines.Set)
	program() *programs.Program
	tools() []string
	undeclaredOutcome() bool
	signIns() []SignInNeed
}

type file interface {
	Name() string
	Path() string
	Description() string
	Source() string
	Settings() []settings.Setting
	Store() *Store
}

type Hook struct {
	file
	trigger
	action action
}

func routineOf(x interface {
	file
	action
}) *Hook {
	return &Hook{action: x, trigger: clock{}, file: x}
}

func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

func (h *Hook) Program() *programs.Program { return h.action.program() }

func (h *Hook) subject() subject { return h.Store().subject(h.Name(), h.Kind()) }

func (h *Hook) key(field string) string { return h.Store().Key(h.Name(), field) }

func (h *Hook) config(a *App, vals settings.Values) (RunConfig, error) {
	c, err := baseConfig(vals, h.key)
	if err == nil {
		err = h.action.config(a, vals, h.Store().data(a.Layout, h.Name()), &c)
	}
	if err != nil {
		return c, err
	}
	return c, h.trigger.config(vals, h.key, &c)
}

func (h *Hook) problems(a *App) []Problem {
	return append(h.action.problems(a), h.trigger.problems(a, true)...)
}

func (h *Hook) check(ctx context.Context, a *App, rd *Readiness) { h.action.check(ctx, a, rd) }

func (h *Hook) reaches(a *App) []string { return h.action.reaches(a) }

func (h *Hook) needs(a *App) []need { return append(h.action.needs(a), h.trigger.needs(a)...) }

func (h *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	ap.Trigger = h.spec()
	return ap, err
}

func (h *Hook) signIns() []SignInNeed {
	return append(append([]SignInNeed{{h.Name(), h.Store().Noun}}, h.action.signIns()...), h.trigger.signIns()...)
}

func (h *Hook) turnOnStep(a *App, c RunConfig) (SetupStep, bool, error) {
	return h.trigger.turnOnStep(a, h, c)
}

func (h *Hook) plan(p *pass, a *App, rd Readiness) { h.trigger.plan(p, a, h, rd) }

func (h *Hook) admit(e *events, a *App, c RunConfig, d dispatch.Due) (occurrence.Occurrence, bool) {
	return h.trigger.admit(e, a, h, c, d)
}

func (h *Hook) overflowed(e *events, a *App, c RunConfig, occ occurrence.Occurrence) {
	h.trigger.overflowed(e, a, h, c, occ)
}

func (h *Hook) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	if err := h.trigger.check(rc.occ); err != nil {
		return &RunResult{Kind: h.Kind()}, err
	}
	rc.trigger, rc.subject = h.trigger, h.subject()
	return h.action.run(ctx, a, rc)
}

type runContext struct {
	occ     occurrence.Occurrence
	started time.Time
	dryRun  bool
	log     io.Writer
	cfg     RunConfig
	trigger trigger
	subject subject
	id      string
	note    func(func(*runstatus.Run))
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
	items, broken, err := a.group(GroupRoutines)
	all := as[*Hook](items)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x *Hook) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

func (a *App) Find(name string) (*Hook, error) { return findAs[*Hook](a, GroupRoutines, name) }
