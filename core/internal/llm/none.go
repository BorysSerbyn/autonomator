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

// none is the none backend: no model, for a machine that only runs
// programs, program hooks and watchers.
type none struct{}

// NewNone is the none backend.
func NewNone(Env) Backend { return none{} }

func (none) Name() string                                             { return NoBackend }
func (none) New() (Runner, error)                                     { return nil, NoModel.Err() }
func (none) Experimental() bool                                       { return false }
func (none) Settings() []string                                       { return nil }
func (none) ModelProviders() []string                                 { return nil }
func (none) DefaultModel() string                                     { return "" }
func (none) AgentModel(string) (string, error)                        { return "", NoModel.Err() }
func (none) Builtins() *BuiltinSet                                    { return nil }
func (none) CheckBuiltins([]string) error                             { return nil }
func (none) Ready() (string, string)                                  { return "", "" }
func (none) ModelProblem(string) *Problem                             { return nil }
func (none) ReachModel(context.Context, string) *Problem              { return nil }
func (none) Usage() string                                            { return usage.KindNone }
func (none) PlanUsage(context.Context) ([]usage.Limit, error)         { return nil, nil }
func (none) Keys() []Key                                              { return nil }
func (none) MCPProblem(context.Context) (string, bool, error)         { return "", false, nil }
func (none) ConnectMCP(context.Context, []string) (bool, bool, error) { return false, false, nil }
