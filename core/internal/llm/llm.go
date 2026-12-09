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

const (
	AnthropicProvider = "anthropic"
	OpenAIProvider    = "openai"
)

type Backend interface {
	Name() string
	New() (Runner, error)
	Info() Info
	AgentModel(model string) (string, error)
	CheckBuiltins(names []string) error
	Ready() (problem, signIn string)
	ModelProblem(model string) *Problem
	ReachModel(ctx context.Context, model string) *Problem
	Usage() string
	PlanUsage(ctx context.Context) ([]usage.Limit, error)
	Keys() []Key
	MCP() (c MCPConfig, ok bool)
}

type Info struct {
	Experimental   bool
	Settings       []string
	ModelProviders []string
	DefaultModel   string
	Builtins       *BuiltinSet
}

type Env struct {
	ReadSettings                       func() (settings.Values, error)
	Secrets                            secrets.Store
	CLIVersions, LoginPath, StatusLine string
	SaveLoginPath                      func(path string) error
}

func (e Env) Settings() (settings.Values, error) {
	if e.ReadSettings == nil {
		return settings.Values{}, errors.New("no settings to read")
	}
	return e.ReadSettings()
}

type Problem struct{ Text, Fix string }

func (p Problem) Err() error {
	if p.Fix == "" {
		return errors.New(p.Text)
	}
	return fmt.Errorf("%s: `%s`", p.Text, p.Fix)
}

type Key struct {
	Name, Kind, Key, Label string
	Former                 []string
	Optional               bool
	Aliases                []string
	Unlisted               bool
	Elsewhere              string
}

func (k Key) Stored(s secrets.Store) (string, error) {
	if s == nil {
		return "", errors.New("no secrets to read")
	}
	v, _, err := secrets.LookupAny(s, append([]string{k.Key}, k.Former...)...)
	return v, err
}

type State struct {
	Name, Problem, SignIn string
	Experimental          bool
}

func StateOf(b Backend) State {
	s := State{Name: b.Name(), Experimental: b.Info().Experimental}
	s.Problem, s.SignIn = b.Ready()
	return s
}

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

type PlanLimitError struct {
	Window   string
	ResetsAt time.Time
	Message  string
}

func (e *PlanLimitError) Error() string { return "claude: " + e.Message }

func (e *PlanLimitError) String() string {
	if e.ResetsAt.IsZero() {
		return fmt.Sprintf("the Claude plan's %s limit is reached", e.Window)
	}
	return fmt.Sprintf("the Claude plan's %s limit is reached until %s", e.Window, e.ResetsAt.Format("Mon 15:04"))
}

type BuiltinTool struct {
	Name, Allows string
	ReadOnly     bool
}

type BuiltinSet struct {
	Tools []BuiltinTool
	Open  bool
}

func (s BuiltinSet) Names() []string {
	out := make([]string, len(s.Tools))
	for i, t := range s.Tools {
		out[i] = t.Name
	}
	return out
}

func (s BuiltinSet) Known(name string) bool { return slices.Contains(s.Names(), name) }

func (s BuiltinSet) ReadOnly(name string) bool {
	for _, t := range s.Tools {
		if t.Name == name {
			return t.ReadOnly
		}
	}
	return false
}

const NoBackend = "none"

var NoModel = Problem{Text: "this install has no model backend (llm.backend is " + NoBackend + ")",
	Fix: product.Command + " settings set llm.backend <" + strings.Join(modelBackends(), "|") + ">"}

func modelBackends() []string {
	def, _ := settings.Lookup("llm.backend")
	return slices.DeleteFunc(slices.Clone(def.Enum), func(b string) bool { return b == NoBackend })
}

type Unsupported struct{}

func (Unsupported) Info() Info { return Info{} }

func (Unsupported) CheckBuiltins([]string) error { return nil }

func (Unsupported) Ready() (problem, signIn string) { return "", "" }

func (Unsupported) ModelProblem(string) *Problem { return nil }

func (Unsupported) ReachModel(context.Context, string) *Problem { return nil }

func (Unsupported) Usage() string { return usage.KindNone }

func (Unsupported) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }

func (Unsupported) Keys() []Key { return nil }

func (Unsupported) MCP() (MCPConfig, bool) { return MCPConfig{}, false }

type none struct{ Unsupported }

func NewNone(Env) Backend { return none{} }

func (none) Name() string                      { return NoBackend }
func (none) New() (Runner, error)              { return nil, NoModel.Err() }
func (none) AgentModel(string) (string, error) { return "", NoModel.Err() }
