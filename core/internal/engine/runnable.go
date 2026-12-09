package engine

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

// Runnable is a routine of either kind, as the machinery they share sees it:
// the scheduler, the run queue and the routine's own lock, catch-up and
// staleness, waiting for a full wake, keeping the computer awake, pausing,
// stopping, trust, run status, history and notifications. Each kind
// implements it in its own file (llm.go, program.go); nothing else branches
// on a routine's kind.
type Runnable interface {
	Item
	Kind() Kind
	// runConfig resolves the settings every kind has.
	runConfig(a *App) (RunConfig, error)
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
}

// runContext is what a kind's run is told.
type runContext struct {
	occ     occurrence.Occurrence
	started time.Time
	dryRun  bool
	log     io.Writer
	cfg     RunConfig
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
func (a *App) All(kinds ...Kind) ([]Runnable, []Broken, error) {
	items, broken, err := a.group(GroupRoutines)
	all := as[Runnable](items)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x Runnable) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

// Find is the routine of either kind named name: commands that take a name
// find it whatever its kind.
func (a *App) Find(name string) (Runnable, error) { return findAs[Runnable](a, GroupRoutines, name) }

// kindOf is the kind of the routine named name (an LLM routine unless a
// program has the name), for records made without loading it.
func (a *App) kindOf(name string) Kind {
	if programStore.Exists(a.Layout, name) || fileExists(filepath.Join(a.Layout.Hooks(), name), hooks.DescriptionFile) {
		return KindProgram
	}
	return KindLLM
}
