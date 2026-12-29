package llm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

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
	App() string
	Able() Able
	Ready() (problem said.Text, signIn string)
	ReachModel(ctx context.Context, model string) *Problem
	Usage() usage.Meter
	PlanUsage(ctx context.Context) ([]usage.Limit, error)
	Keys() []Key
	MCP() (c MCPConfig, ok bool)
}

type Able interface {
	AgentModel(model string) (string, error)
	ModelProblem(model string) *Problem
	CheckBuiltins(names []string) error
}

type NotKnown struct{}

func (NotKnown) AgentModel(string) (string, error) { return "", nil }

func (NotKnown) ModelProblem(string) *Problem { return nil }

func (NotKnown) CheckBuiltins([]string) error { return nil }

type AbleToRunAll struct{}

func (AbleToRunAll) AgentModel(model string) (string, error) { return model, nil }

func (AbleToRunAll) ModelProblem(string) *Problem { return nil }

func (AbleToRunAll) CheckBuiltins([]string) error { return nil }

type Info struct {
	Experimental   bool
	Settings       []string
	ModelProviders []string
	DefaultModel   string
	Builtins       *BuiltinSet
}

type Env struct {
	Secrets                            secrets.Store
	CLIVersions, LoginPath, StatusLine string
	SaveLoginPath                      func(path string) error
}

type ServesModels interface {
	Served(ctx context.Context) Served
}

type Served struct {
	Models               []string
	Listed               bool
	NeedsKey, KeyRefused bool
	Problem              string
}

type Problem struct{ Text, Fix said.Text }

func (p Problem) Err() error {
	if p.Fix.IsZero() {
		return &said.Error{Text: p.Text}
	}
	return said.Errorf("%s: `%s`", p.Text, p.Fix)
}

type Key struct {
	Name, Kind, Key, Label string
	Optional               bool
	Elsewhere              string
}

func (k Key) Stored(s secrets.Store) (string, error) {
	if s == nil {
		return "", errors.New("no secrets to read")
	}
	v, _, err := secrets.Lookup(s, k.Key)
	return v, err
}

type State struct {
	Name, SignIn string
	Problem      said.Text
	Experimental bool
}

func StateOf(b Backend) State {
	s := State{Name: b.Name(), Experimental: b.Info().Experimental}
	s.Problem, s.SignIn = b.Ready()
	return s
}

func (s State) Status() said.Text {
	name := s.Name
	switch {
	case s.Name == "":
		return said.T("No model backend is chosen yet")
	case s.Name == NoBackend:
		return said.T("No model backend: only programs and streams run")
	case s.Experimental:
		name += " (experimental, untested)"
	}
	if s.Problem.IsZero() {
		return said.T("Runs with " + name + ", ready")
	}
	return said.T("Runs with "+name+", but ", s.Problem)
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

const NoBackend = settings.NoBackend

func choose() said.Text {
	return said.T(said.Cmd("settings", "set", settings.BackendSetting, "<backend>"))
}

var (
	NoModel   = Problem{Text: said.T("this install has no provider set up, and is set to need none (" + settings.NeedsProvider + ")"), Fix: choose()}
	NotChosen = Problem{Text: said.T("no model backend is chosen yet"), Fix: choose()}
)

type Unsupported struct{}

func (Unsupported) Info() Info { return Info{} }

func (Unsupported) App() string { return "" }

func (Unsupported) Able() Able { return AbleToRunAll{} }

func (Unsupported) Ready() (problem said.Text, signIn string) { return said.Text{}, "" }

func (Unsupported) ReachModel(context.Context, string) *Problem { return nil }

func (Unsupported) Usage() usage.Meter { return usage.NoMeter{} }

func (Unsupported) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }

func (Unsupported) Keys() []Key { return nil }

func (Unsupported) MCP() (MCPConfig, bool) { return MCPConfig{}, false }

type none struct{ Unsupported }

type ableToRunNothing struct{ AbleToRunAll }

func (ableToRunNothing) AgentModel(string) (string, error) { return "", NoModel.Err() }
func (ableToRunNothing) ModelProblem(string) *Problem      { return &NoModel }

func (none) Able() Able { return ableToRunNothing{} }

func NewNone() Backend { return none{} }

func (none) Name() string         { return NoBackend }
func (none) New() (Runner, error) { return nil, NoModel.Err() }

type notChosen struct{ Unsupported }

func (notChosen) Able() Able { return NotKnown{} }

func (notChosen) Ready() (said.Text, string) { return NotChosen.Text, "" }

func NewNotChosen() Backend { return notChosen{} }

func (notChosen) Name() string         { return "" }
func (notChosen) New() (Runner, error) { return nil, NotChosen.Err() }

type notSetUp struct {
	Unsupported
	name string
	why  Problem
}

func NotSetUp(name string, why Problem) Backend { return notSetUp{name: name, why: why} }

func (b notSetUp) Able() Able { return NotKnown{} }

func (b notSetUp) Ready() (said.Text, string) { return b.why.Text, "" }

func (b notSetUp) Name() string         { return b.name }
func (b notSetUp) New() (Runner, error) { return nil, b.why.Err() }
