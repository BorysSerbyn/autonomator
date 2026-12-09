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

// Kind is what a routine runs: a prompt, on a model (an LLM routine), or an
// executable (a program); neither is what "routine" means by default.
type Kind string

// Kinds of routine.
const (
	KindLLM     Kind = "llm"
	KindProgram Kind = "program"
)

// Kinds are every kind.
var Kinds = []Kind{KindLLM, KindProgram}

// Written is the kind as files and outputs write it: absent for an LLM
// routine, so what was written before programs existed reads the same.
func (k Kind) Written() string {
	if k == KindLLM {
		return ""
	}
	return string(k)
}

// ParseKind reads a kind as written: empty is llm.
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

// Hook is a routine, a program or a hook: an action run on a trigger, its
// schedule or a watcher's events.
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

// Kind is its action's kind.
func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

// Prompt is the prompt it runs; nil for a program.
func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

// Program is the program it runs; nil for a prompt.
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

// RunResult is how a run went: what every kind has, and its kind's own
// section.
type RunResult struct {
	Kind Kind
	// Inputs are what an LLM routine's prompt was given (today, since, ...).
	Inputs map[string]any
	// Agent is an LLM routine's: what the model did.
	Agent *llm.Result
	// Program is a program's: its exit code, summary and output.
	Program *programs.Execution
	// Note is what a successful run's record says ("nothing to do: …", a
	// program's summary); empty when there's nothing to say.
	Note string
	// Line is the run in one line, for logs.
	Line string
}

// All is every routine of the kinds asked for (every kind when none are),
// sorted by name, and those that don't load. A name both kinds have is
// broken for both: neither runs until one is deleted.
func (a *App) All(kinds ...Kind) ([]*Hook, []Broken, error) {
	items, broken, err := a.group(GroupRoutines)
	all := as[*Hook](items)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x *Hook) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

// Find is the routine of either kind named name: commands that take a name
// find it whatever its kind.
func (a *App) Find(name string) (*Hook, error) { return findAs[*Hook](a, GroupRoutines, name) }
