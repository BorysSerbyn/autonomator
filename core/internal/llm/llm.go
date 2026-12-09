// Package llm runs a routine's prompt on a model backend: Claude Code,
// Codex, or a model API (internal/llm/claudecode, codex and api; the
// registry in internal/llm/registry picks one by the llm.backend setting).
// What every backend shares lives here: the Backend interface, the run loop
// (it connects the routine's MCP servers, exposes exactly the allowed tools
// through a gateway, which logs calls, records writes and intercepts them in
// dry-run, and hands prompt and tools to the backend's Runner), the outcome
// contract, the run's record, and running an agent CLI.
package llm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// Model providers a routine's model names (<provider>/<model>): Claude's
// (Claude Code, the api backend on Anthropic's API) and OpenAI's (Codex, the
// api backend elsewhere).
const (
	AnthropicProvider = "anthropic"
	OpenAIProvider    = "openai"
)

// Backend is one model backend (an llm.backend value), on the app's Env. A
// backend without a capability answers with zero values (Unsupported's): no
// plan usage, no model to reach, no built-in tools, no agent CLI.
type Backend interface {
	// Name is its llm.backend value.
	Name() string
	// New is what runs routines on it, or why nothing can.
	New() (Runner, error)
	// Info is what it says of itself, on any Env.
	Info() Info
	// AgentModel maps a routine's model (as written in its file) to what its
	// agent CLI takes, or the API runs; "" means the CLI's default.
	AgentModel(model string) (string, error)
	// CheckBuiltins says whether names are among Info's Builtins.
	CheckBuiltins(names []string) error
	// Ready says what keeps it from running routines, in plain words (""
	// when nothing does), and the sign-in that fixes it, when one does.
	Ready() (problem, signIn string)
	// ModelProblem says what keeps a routine's model from running on it,
	// without connecting to anything (nil when nothing does).
	ModelProblem(model string) *Problem
	// ReachModel connects to the server that runs a routine's model and
	// says why the model can't run there (nil when it can, or when there's
	// nothing to reach). It connects, so only doctor and routines check ask.
	ReachModel(ctx context.Context, model string) *Problem
	// Usage is the kind of usage limit its runs count against now
	// (usage.KindPlan, KindBudget or KindNone); PlanUsage reads the plan's
	// limits, on a backend whose Usage is KindPlan.
	Usage() string
	PlanUsage(ctx context.Context) ([]usage.Limit, error)
	// Keys are the secrets `auth login` stores for it.
	Keys() []Key
	// MCP is where its agent CLI keeps its MCP servers; ok is false on a
	// backend with no agent CLI, or whose CLI is missing or too old
	// (Ready's problem).
	MCP() (c MCPConfig, ok bool)
}

// Info is what a backend says of itself.
type Info struct {
	// Experimental is a backend not yet tried against the real service:
	// its status says so wherever it's chosen (setup).
	Experimental bool
	// Settings are the settings it needs set (api: its URL and model), for
	// setup to show with the backend.
	Settings []string
	// ModelProviders are the providers a routine's model may name on it
	// (<provider>/<model>); DefaultModel says in words what runs when a
	// routine names none.
	ModelProviders []string
	DefaultModel   string
	// Builtins are the names a routine's builtinTools take on it (nil: none).
	Builtins *BuiltinSet
}

// Env is what a backend reads from the app. The zero Env reads nothing: on
// it, a backend still describes itself (its models and built-in tools).
type Env struct {
	// ReadSettings reads the app-wide settings' values.
	ReadSettings func() (settings.Values, error)
	Secrets      secrets.Store
	// CLIVersions caches the agent CLIs' versions; LoginPath is the login
	// shell's PATH, saved again by SaveLoginPath when a CLI isn't found;
	// StatusLine is the Claude Code status line the app wrapped.
	CLIVersions, LoginPath, StatusLine string
	SaveLoginPath                      func(path string) error
}

// Settings are the app-wide settings' values, read now.
func (e Env) Settings() (settings.Values, error) {
	if e.ReadSettings == nil {
		return settings.Values{}, errors.New("no settings to read")
	}
	return e.ReadSettings()
}

// Problem is what keeps a backend or a routine's model from running, and
// the command that fixes it ("" when none does).
type Problem struct{ Text, Fix string }

// Err is the problem as an error.
func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

// Key is a secret a backend reads, as `auth login <Name>` stores it.
type Key struct {
	// Name is the sign-in's name; Kind is api-key or token.
	Name, Kind string
	Key, Label string
	// Former are keys it was stored under before Key: still read, and
	// forgotten with it.
	Former []string
	// Optional is a key the backend works without.
	Optional bool
	// Aliases are other names `auth login` takes for it; an Unlisted key is
	// named only by them (`auth status` doesn't list it).
	Aliases  []string
	Unlisted bool
	// Elsewhere, on a backend whose agent CLI keeps its own sign-in, says
	// how to sign in there: the app keeps no key for it.
	Elsewhere string
}

// Stored is the key's value, under Key or a former one; err is one that
// can't be read (a locked keychain), never taken for one that isn't stored.
func (k Key) Stored(s secrets.Store) (string, error) {
	if s == nil {
		return "", errors.New("no secrets to read")
	}
	v, _, err := secrets.LookupAny(s, append([]string{k.Key}, k.Former...)...)
	return v, err
}

// State is a backend and what keeps it from running routines (Problem ""
// when nothing does), with the sign-in that fixes it.
type State struct {
	Name, Problem, SignIn string
	Experimental          bool
}

// StateOf says whether b can run routines now.
func StateOf(b Backend) State {
	s := State{Name: b.Name(), Experimental: b.Info().Experimental}
	s.Problem, s.SignIn = b.Ready()
	return s
}

// Status is the backend and its state in words.
func (s State) Status() string {
	if s.Name == NoBackend {
		return "No model backend: only programs, program hooks and watchers run"
	}
	name := s.Name
	if s.Experimental {
		name += " (experimental, untested)"
	}
	if s.Problem != "" {
		return "Runs with " + name + ", but " + s.Problem
	}
	return "Runs with " + name + ", ready"
}

// PlanLimitError is a claude-code run that hit the Claude plan's usage limit
// (Claude Code: "You've hit your session limit · resets 3:45pm").
type PlanLimitError struct {
	// Window is "session" (the 5-hour limit) or "weekly".
	Window string
	// ResetsAt is when the limit resets; zero when Claude Code didn't say.
	ResetsAt time.Time
	Message  string
}

func (e *PlanLimitError) Error() string { return "claude: " + e.Message }

// String says when the limit resets, for reasons.
func (e *PlanLimitError) String() string {
	if e.ResetsAt.IsZero() {
		return fmt.Sprintf("the Claude plan's %s limit is reached", e.Window)
	}
	return fmt.Sprintf("the Claude plan's %s limit is reached until %s", e.Window, e.ResetsAt.Format("Mon 15:04"))
}
