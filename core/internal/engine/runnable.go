package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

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

// action is what a Hook runs: an LLM routine's prompt (llm.go) or a
// program (program.go). Each kind implements it in its own file; nothing
// else branches on a routine's kind.
type action interface {
	Item
	Kind() Kind
	// runConfig resolves the settings every kind has.
	runConfig(a *App, vals settings.Values) (RunConfig, error)
	// problems keep it from running whether trusted or not, as far as can be
	// told without connecting to anything (its config resolved).
	problems(a *App) []Problem
	// check adds what connecting finds (an LLM routine's servers, tools and
	// model).
	check(ctx context.Context, a *App, rd *Readiness)
	// reaches are the sign-ins it needs (`auth login` names).
	reaches(a *App) []string
	// run runs it once it has its turn (App.Run does the rest).
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	// prompt is its prompt, with the set it's in (its partials); nil for a
	// program. program is its program; nil for a prompt.
	prompt() (*routines.Routine, *routines.Set)
	program() *programs.Program
	tools() []string
	undeclaredOutcome() bool
	signIns() []SignInNeed
}

// file is the file something installed is kept as.
type file interface {
	Name() string
	// Path is its file: a prompt, or a description file.
	Path() string
	Description() string
	// Source is its file as written.
	Source() string
	// Settings are its own settings (<group>.<name>.<field>), with defaults
	// from its file.
	Settings() []settings.Setting
	// Store is the folder it's kept in.
	Store() *Store
}

// Hook is a routine, a program or a hook: an action run on a trigger, its
// schedule or a watcher's events. Everything around a run is the same for
// all: the dispatcher, the run queue and its own lock, catch-up and
// staleness, waiting for a full wake, keeping the computer awake, pausing,
// stopping, trust, run status, history and notifications.
type Hook struct {
	// file is what it's kept as: a routine's or a program's file, or a
	// hook's folder.
	file
	action  action
	Trigger Trigger
}

// routineOf is x on its schedule.
func routineOf(x action) *Hook { return &Hook{action: x, Trigger: clock{}, file: x} }

// Kind is its action's kind.
func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

// Prompt is the prompt it runs; nil for a program.
func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

// Program is the program it runs; nil for a prompt.
func (h *Hook) Program() *programs.Program { return h.action.program() }

// Watcher is the watcher it listens to; "" for one on a schedule.
func (h *Hook) Watcher() string {
	if on := h.Trigger.Listens(); on != nil {
		return on.Watcher
	}
	return ""
}

func (h *Hook) subject() subject {
	return subject{name: h.Name(), kind: h.Kind(), hook: h.Trigger.InHooks()}
}

// problems: its action's, and what keeps its trigger from setting it off.
func (h *Hook) problems(a *App) []Problem {
	return append(h.action.problems(a), h.Trigger.problems(a, true)...)
}

func (h *Hook) check(ctx context.Context, a *App, rd *Readiness) { h.action.check(ctx, a, rd) }

func (h *Hook) reaches(a *App) []string { return h.action.reaches(a) }

// needs: its action's, and its trigger's (a watcher's).
func (h *Hook) needs(a *App) []need { return append(h.action.needs(a), h.Trigger.needs(a)...) }

// approval: its action's, and its trigger's: another watcher or event type,
// or batching, needs another review.
func (h *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	if err == nil {
		ap.Trigger = h.Trigger.approval()
	}
	return ap, err
}

func (h *Hook) run(ctx context.Context, a *App, rc runContext) (*RunResult, error) {
	if err := h.Trigger.check(rc.occ); err != nil {
		return &RunResult{Kind: h.Kind()}, err
	}
	rc.trigger = h.Trigger
	return h.action.run(ctx, a, rc)
}

// runContext is what a kind's run is told.
type runContext struct {
	occ     occurrence.Occurrence
	started time.Time
	dryRun  bool
	log     io.Writer
	cfg     RunConfig
	trigger Trigger
	// id is the run's history ID.
	id string
	// note changes what run status shows of the run while it runs (its
	// session, backend); dry runs show nothing.
	note func(func(*runstatus.Run))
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
