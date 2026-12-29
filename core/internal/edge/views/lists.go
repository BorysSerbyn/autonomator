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

func actions(in engine.Offers) Actions                           { return each(in, action) }
func streamEvents(in []engine.StreamEventFacts) []StreamEvent    { return each(in, streamEvent) }
func dependencyRows(in []engine.DependencyFacts) []DependencyRow { return each(in, dependencyRow) }

func appViewPtr(in *engine.AppFacts) *AppView                      { return ptr(in, appView) }
func permissionViewPtr(in *engine.PermissionFacts) *PermissionView { return ptr(in, permissionView) }
func signInViewPtr(in *engine.SignInFacts) *SignInView             { return ptr(in, signInView) }
func streamViewPtr(in *engine.StreamFacts) *StreamView             { return ptr(in, streamView) }
func pluginViewPtr(in *engine.PluginFacts) *PluginView             { return ptr(in, pluginView) }
func datasetViewPtr(in *engine.DatasetFacts) *DatasetView          { return ptr(in, datasetView) }

func dependents(in []engine.DependentFacts) []DependentRow {
	return each(in, func(f engine.DependentFacts) DependentRow { return DependentRow{Name: f.Name, Off: f.Off} })
}

func scriptPtr(in *engine.ScriptFacts) *ExternalAppScript {
	return ptr(in, func(f engine.ScriptFacts) ExternalAppScript {
		return ExternalAppScript{Path: f.Path, Checksum: f.Checksum}
	})
}

func programViewPtr(in *engine.ProgramFacts) *ProgramView {
	return ptr(in, func(f engine.ProgramFacts) ProgramView {
		v := ProgramView{Executable: f.Executable, Checksum: f.Checksum, Args: f.Args, Writes: f.Writes,
			WritesText: "Doesn't write: it runs as it is in a dry run",
			Secrets: each(f.Secrets, func(s engine.ProgramSecretFacts) ProgramSecretView {
				return ProgramSecretView{Name: s.Name, Env: s.Env, Stored: s.Stored}
			})}
		if v.Writes {
			v.WritesText = "Writes: a dry run passes it --dry-run"
		}
		return v
	})
}
