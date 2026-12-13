package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

func Stream(f engine.StreamFacts) StreamView {
	v := streamView(f)
	v.FileTitle, v.HooksTitle, v.TrustNote = streamFileTitle, streamHooksTitle, streamTrustNote
	v.ReadOnlyNote = "Read-only: the app's copy. Update it from a terminal (`" + product.Command + " streams update " + v.Name + " --from <folder>/" + streams.DescriptionFile + "`)."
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

func Streams(fs []engine.StreamFacts) []StreamView { return each(fs, Stream) }

func App(f engine.AppFacts) AppView                      { return appView(f) }
func Apps(fs []engine.AppFacts) []AppView                { return each(fs, appView) }
func Permission(f engine.PermissionFacts) PermissionView { return permissionView(f) }
func SignIn(f engine.SignInFacts) SignInView             { return signInView(f) }
func SignIns(fs []engine.SignInFacts) []SignInView       { return each(fs, signInView) }
func Plugin(f engine.PluginFacts) PluginView {
	v := pluginView(f)
	wordRows(v.Dependencies, v.Name)
	return v
}
func Plugins(fs []engine.PluginFacts) []PluginView { return each(fs, Plugin) }
func Rows(fs []engine.DependencyFacts, of string) []DependencyRow {
	rows := dependencyRows(fs)
	wordRows(rows, of)
	return rows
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
	return "it doesn't declare the events it prints: list them under events in its " + streams.DescriptionFile +
		" (like key.end: End key pressed), so " + edge.ClockNouns + " pick from them and say what each means"
}

func streamSummary(f engine.StreamFacts) string {
	switch f.State {
	case "broken":
		return words.Capitalize(Fix(f.Problem))
	case "untrusted":
		return "Not trusted (" + Fix(f.Untrusted) + ")"
	case "paused":
		return "Paused"
	case "held":
		return "Stopped: " + f.Held
	case "failing":
		return "Failing: " + Say(f.Error)
	}
	return modeText(f)
}
