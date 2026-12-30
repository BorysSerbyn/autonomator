package llm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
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
	CLI() *InstalledCLI
	Able() Able
	Ready() (problem said.Text, signIn string)
	Usage() usage.Meter
	PlanUsage(ctx context.Context) ([]usage.Limit, error)
	Keys() []Key
	MCP() (c MCPConfig, ok bool)
}

type Able interface {
	RunsOn(model string) (string, error)
	Efforts() []string
	IsAnAgent() bool
	CheckBuiltins(names []string, fixed Fixed) error
}

func CheckEffort(of string, is Able, effort string) error {
	takes := is.Efforts()
	switch {
	case effort == "" || slices.Contains(takes, effort):
		return nil
	case len(takes) == 0:
		return fmt.Errorf("%s takes no effort", of)
	}
	return fmt.Errorf("%s has no effort %q: it takes %s", of, effort, strings.Join(takes, ", "))
}

type AbleToRunAll struct{}

func (AbleToRunAll) RunsOn(model string) (string, error) { return model, nil }

func (AbleToRunAll) Efforts() []string {
	return []string{"none", "low", "medium", "high", "xhigh", "max"}
}

func (AbleToRunAll) IsAnAgent() bool { return true }

func (AbleToRunAll) CheckBuiltins([]string, Fixed) error { return nil }

type Info struct {
	Title, RunsOn  string
	Description    string
	About, NoLimit string
	Experimental   bool
	Fields         []settings.Field
	Ignores        []settings.Field
	Models         []string
	DefaultModel   string
	Builtins       *BuiltinSet
}

type Env struct {
	Secrets  secrets.Store
	KnownCLI *InstalledCLI
}

type SignsItselfIn interface {
	SignsIn(ctx context.Context, says io.Writer) error
	SignedOut(ctx context.Context) said.Text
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

func NeedsAKey(b Backend) bool {
	return slices.ContainsFunc(b.Keys(), func(k Key) bool { return k.Key != "" && !k.Optional })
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

func StateOf(b Backend, signedOut func(SignsItselfIn) said.Text) State {
	s := State{Name: b.Name(), Experimental: b.Info().Experimental}
	s.Problem, s.SignIn = b.Ready()
	if own, itself := b.(SignsItselfIn); itself && s.Problem.IsZero() {
		if s.Problem = signedOut(own); !s.Problem.IsZero() {
			s.SignIn = b.Name()
		}
	}
	return s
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
	WebOnly      bool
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

type Unsupported struct{}

func (Unsupported) Info() Info { return Info{} }

func (Unsupported) App() string { return "" }

func (Unsupported) CLI() *InstalledCLI { return nil }

func (Unsupported) Able() Able { return AbleToRunAll{} }

func (Unsupported) Ready() (problem said.Text, signIn string) { return said.Text{}, "" }

func (Unsupported) Usage() usage.Meter { return usage.NoMeter{} }

func (Unsupported) PlanUsage(context.Context) ([]usage.Limit, error) { return nil, nil }

func (Unsupported) Keys() []Key { return nil }

func (Unsupported) MCP() (MCPConfig, bool) { return MCPConfig{}, false }
