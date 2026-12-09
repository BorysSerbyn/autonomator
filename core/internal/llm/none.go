package llm

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

// NoBackend is llm.backend's value for no model at all.
const NoBackend = "none"

// NoModel is why nothing runs on a model on the none backend.
var NoModel = Problem{Text: "this install has no model backend (llm.backend is " + NoBackend + ")",
	Fix: product.Command + " settings set llm.backend <" + strings.Join(modelBackends(), "|") + ">"}

func modelBackends() []string {
	def, _ := settings.Lookup("llm.backend")
	return slices.DeleteFunc(slices.Clone(def.Enum), func(b string) bool { return b == NoBackend })
}

// Unsupported is a backend's answers for what it doesn't support: embedded,
// it's the zero answer of each.
type Unsupported struct{}

// Info is nothing said.
func (Unsupported) Info() Info { return Info{} }

// CheckBuiltins checks nothing: with no built-in tools, a run refuses any.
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

// none is the none backend: no model, for a machine that only runs
// programs, program hooks and watchers.
type none struct{ Unsupported }

// NewNone is the none backend.
func NewNone(Env) Backend { return none{} }

func (none) Name() string                      { return NoBackend }
func (none) New() (Runner, error)              { return nil, NoModel.Err() }
func (none) AgentModel(string) (string, error) { return "", NoModel.Err() }
