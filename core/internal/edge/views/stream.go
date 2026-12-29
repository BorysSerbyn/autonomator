package views

import (
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Stream(f engine.StreamFacts) StreamView {
	v := streamView(f)
	v.Health, v.Summary = streamStands(f)
	v.FileTitle, v.HooksTitle, v.TrustNote = streamFileTitle, streamHooksTitle, streamTrustNote
	v.ReadOnlyNote = "Read-only: the app's copy. Update it from a terminal (`" + product.Command + " streams update " + v.Name + " --from <folder>/" + streams.File + "`)."
	names := make([]string, 0, len(v.Dependents))
	for _, d := range v.Dependents {
		names = append(names, d.Name)
	}
	v.ListText, v.HooksText = streamListeners(names)
	for i, e := range v.Events {
		v.Events[i].HooksText = eventListeners(e.Hooks)
	}
	wordRows(v.Dependencies, v.Name)
	for i, ac := range v.Actions {
		v.Actions[i].Help = streamHelps[ac.Name]
		if ac.Name == "delete" {
			v.Actions[i].Confirm = &Confirm{Title: "Delete " + v.Name + "?", Text: streamDeleteText}
		}
	}
	return v
}

func App(f engine.AppFacts) AppView                   { return appView(f) }
func Apps(fs []engine.AppFacts) []AppView             { return each(fs, appView) }
func Dataset(f engine.DatasetFacts) DatasetView       { return datasetView(f) }
func Datasets(fs []engine.DatasetFacts) []DatasetView { return each(fs, datasetView) }

func whatItKeeps(kinds []datasets.Kind) []Fact {
	return each(kinds, func(k datasets.Kind) Fact { return Fact{k.Name, k.Path + ", kept " + k.KeptFor()} })
}

func SignIns(fs []engine.SignInFacts) []SignInView { return each(fs, signInView) }
func Plugin(f engine.PluginFacts) PluginView {
	v := pluginView(f)
	wordRows(v.Dependencies, v.Name)
	return v
}

func pluginReach(f engine.PluginFacts) []Fact {
	var out []Fact
	switch f.Kind {
	case "remote":
		out = append(out, Fact{"Address", f.Endpoint})
	case "local":
		out = append(out, Fact{"Command", strings.Join(append([]string{f.Endpoint}, f.Args...), " ")})
	}
	for _, path := range slices.Sorted(maps.Keys(f.Files)) {
		out = append(out, Fact{"File", path + "\nsha-256 " + f.Files[path]})
	}
	if len(f.Secrets) > 0 {
		out = append(out, Fact{"Secrets", strings.Join(f.Secrets, ", ")})
	}
	return out
}

func Plugins(fs []engine.PluginFacts) []PluginView { return each(fs, Plugin) }

func PluginChecked(f engine.PluginChecked) PluginCheck {
	return PluginCheck{PluginView: Plugin(f.PluginFacts), OK: f.Problem.IsZero(), Problem: Say(f.Problem), NeedsSignIn: f.NeedsSignIn}
}

func Permissions(f engine.PermissionReportFacts) PermissionReport {
	return PermissionReport{CheckedAt: f.CheckedAt, Permissions: each(f.Permissions, permissionView)}
}

func Requested(f engine.PermissionRequestFacts) PermissionRequest {
	return PermissionRequest{PermissionView: permissionView(f.PermissionFacts), Asked: f.Asked, Why: Fix(f.Why), Instructions: f.Instructions}
}

func streamHint(undeclared bool) string {
	if !undeclared {
		return ""
	}
	return words.Capitalize(StreamHint()) + "."
}

func StreamHint() string {
	return "it doesn't declare the events it prints: list them under events in its " + streams.File +
		" (like key.end: End key pressed), so " + edge.EventNouns + " pick from them and say what each means"
}

func streamStands(f engine.StreamFacts) (runstatus.Health, string) {
	switch h := f.Node.Status.Health; {
	case f.Held != "":
		return runstatus.HealthNone, "Stopped: " + f.Held
	case h == runstatus.HealthOK:
		return h, modeText(f)
	default:
		return h, words.Capitalize(nodeSummary(f.Node))
	}
}
