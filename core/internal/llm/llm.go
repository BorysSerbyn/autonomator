// Package llm runs a routine's prompt on a model backend (llm/claudecode,
// codex, api; picked by llm/registry). What they share lives here: the
// Backend interface, the run loop and its tool gateway, the outcome
// contract, the run's record, and running an agent CLI.
package llm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// Model providers a routine's model names (<provider>/<model>).
const (
	AnthropicProvider = "anthropic"
	OpenAIProvider    = "openai"
)

// Backend is one model backend (an llm.backend value), on the app's Env;
// what it lacks answers with Unsupported's zero values.
type Backend interface {
	Name() string
	// New is what runs routines on it, or why nothing can.
	New() (Runner, error)
	Info() Info
	// AgentModel maps a routine's model to what its CLI or API takes ("":
	// the default).
	AgentModel(model string) (string, error)
	// CheckBuiltins says whether names are among Info's Builtins.
	CheckBuiltins(names []string) error
	// Ready says what keeps it from running routines ("" when nothing),
	// and the sign-in that fixes it.
	Ready() (problem, signIn string)
	// ModelProblem checks a routine's model without connecting; ReachModel
	// connects to its server (only doctor and routines check ask).
	ModelProblem(model string) *Problem
	ReachModel(ctx context.Context, model string) *Problem
	// Usage is the usage.Kind* its runs count against now; PlanUsage reads
	// the plan's limits when that's KindPlan.
	Usage() string
	PlanUsage(ctx context.Context) ([]usage.Limit, error)
	// Keys are the secrets `auth login` stores for it.
	Keys() []Key
	// MCP is its agent CLI's MCP servers; ok is false with no CLI, or one
	// missing or too old.
	MCP() (c MCPConfig, ok bool)
}

// Info is what a backend says of itself, on any Env.
type Info struct {
	// Experimental: not yet tried against the real service (setup says so).
	Experimental bool
	// Settings are those it needs set, shown by setup with it.
	Settings []string
	// ModelProviders a routine's model may name on it; DefaultModel says in
	// words what runs when it names none.
	ModelProviders []string
	DefaultModel   string
	// Builtins are the names builtinTools take on it (nil: none).
	Builtins *BuiltinSet
}

// Env is what a backend reads from the app; on the zero Env it still
// describes itself.
type Env struct {
	ReadSettings func() (settings.Values, error)
	Secrets      secrets.Store
	// CLIVersions caches the agent CLIs' versions; LoginPath is the login
	// shell's PATH (SaveLoginPath saves it again); StatusLine is the Claude
	// Code status line the app wrapped.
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

// Problem is what keeps a backend or model from running, and its fix.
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
	// Kind is api-key or token; Former are keys it was stored under before
	// (still read); Optional is one the backend works without.
	Name, Kind, Key, Label string
	Former                 []string
	Optional               bool
	// Aliases are other names `auth login` takes for it; an Unlisted key
	// is named only by them.
	Aliases  []string
	Unlisted bool
	// Elsewhere says how to sign in to a CLI that keeps its own sign-in.
	Elsewhere string
}

// Stored is the key's value, under Key or a former one; err is one that
// can't be read (a locked keychain).
func (k Key) Stored(s secrets.Store) (string, error) {
	if s == nil {
		return "", errors.New("no secrets to read")
	}
	v, _, err := secrets.LookupAny(s, append([]string{k.Key}, k.Former...)...)
	return v, err
}

// State is a backend and what Ready says of it.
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

// PlanLimitError is a claude-code run that hit the Claude plan's usage
// limit: Window is "session" (5-hour) or "weekly"; ResetsAt zero is unsaid.
type PlanLimitError struct {
	Window   string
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

// BuiltinTool is a name builtinTools takes on an agent CLI backend: what it
// Allows, and whether it's ReadOnly (dry runs keep only those: the gateway
// can't intercept built-ins).
type BuiltinTool struct {
	Name, Allows string
	ReadOnly     bool
}

// BuiltinSet is the names builtinTools take on an agent CLI backend.
type BuiltinSet struct {
	// When Open, any of the CLI's own tool names goes, and Tools are the
	// common ones.
	Tools []BuiltinTool
	Open  bool
}

// Names are the tools' names, in order.
func (s BuiltinSet) Names() []string {
	out := make([]string, len(s.Tools))
	for i, t := range s.Tools {
		out[i] = t.Name
	}
	return out
}

// Known is whether name is one of the set's tools.
func (s BuiltinSet) Known(name string) bool { return slices.Contains(s.Names(), name) }

// ReadOnly is whether name is a read-only tool of the set.
func (s BuiltinSet) ReadOnly(name string) bool {
	for _, t := range s.Tools {
		if t.Name == name {
			return t.ReadOnly
		}
	}
	return false
}

// NoBackend is llm.backend's value for no model at all.
const NoBackend = "none"

// NoModel is why nothing runs on a model on the none backend.
var NoModel = Problem{Text: "this install has no model backend (llm.backend is " + NoBackend + ")",
	Fix: product.Command + " settings set llm.backend <" + strings.Join(modelBackends(), "|") + ">"}

func modelBackends() []string {
	def, _ := settings.Lookup("llm.backend")
	return slices.DeleteFunc(slices.Clone(def.Enum), func(b string) bool { return b == NoBackend })
}

// Unsupported answers zero for each capability a backend lacks, embedded.
type Unsupported struct{}

// Info is nothing said.
func (Unsupported) Info() Info { return Info{} }

// CheckBuiltins checks nothing.
func (Unsupported) CheckBuiltins([]string) error { return nil }

// Ready is nothing in the way.
func (Unsupported) Ready() (problem, signIn string) { return "", "" }

// ModelProblem is none.
func (Unsupported) ModelProblem(string) *Problem { return nil }

// ReachModel reaches nothing.
func (Unsupported) ReachModel(context.Context, string) *Problem { return nil }

// Usage is no usage limit.
func (Unsupported) Usage() string { return usage.KindNone }

// PlanUsage is no plan.
func (Unsupported) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }

// Keys are none.
func (Unsupported) Keys() []Key { return nil }

// MCP is no agent CLI.
func (Unsupported) MCP() (MCPConfig, bool) { return MCPConfig{}, false }

type none struct{ Unsupported }

// NewNone is the none backend.
func NewNone(Env) Backend { return none{} }

func (none) Name() string                      { return NoBackend }
func (none) New() (Runner, error)              { return nil, NoModel.Err() }
func (none) AgentModel(string) (string, error) { return "", NoModel.Err() }
