package views

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

type Actions []Action

func (as Actions) Has(name string) bool {
	return slices.ContainsFunc(as, func(a Action) bool { return a.Name == name })
}

func each[F, V any](in []F, f func(F) V) []V {
	if in == nil {
		return nil
	}
	out := make([]V, len(in))
	for i, x := range in {
		out[i] = f(x)
	}
	return out
}

func ptr[F, V any](in *F, f func(F) V) *V {
	if in == nil {
		return nil
	}
	v := f(*in)
	return &v
}

func actions(in engine.Actions) Actions                          { return each(in, action) }
func streamEvents(in []engine.StreamEventFacts) []StreamEvent    { return each(in, streamEvent) }
func dependencyRows(in []engine.DependencyFacts) []DependencyRow { return each(in, dependencyRow) }

func appViewPtr(in *engine.AppFacts) *AppView                      { return ptr(in, appView) }
func permissionViewPtr(in *engine.PermissionFacts) *PermissionView { return ptr(in, permissionView) }
func signInViewPtr(in *engine.SignInFacts) *SignInView             { return ptr(in, signInView) }
func streamViewPtr(in *engine.StreamFacts) *StreamView             { return ptr(in, streamView) }
func pluginViewPtr(in *engine.PluginFacts) *PluginView             { return ptr(in, pluginView) }
