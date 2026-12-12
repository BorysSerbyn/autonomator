package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func hookView(a *engine.App, status *runstatus.Status, x *engine.Hook) engine.HookView {
	v := x.View(a, status, time.Now())
	v.Actions = origin{}.actions(hookRowState(v))
	return v
}

func init() {
	qualifies(func(o origin, v *engine.HookView) {
		o.standing(v.Name, &v.Health, &v.Summary, &v.Running)
		o.of(&v.Name)
		if v.On != nil {
			o.of(&v.On.Stream)
		}
		o.run(v.LastRun)
		o.needs(v.Permissions)
		o.gaps(v.GapList)
		v.Path, v.Folder = "", ""
		v.Remote, v.RemoteState, v.Actions = o.Remote, o.State, o.actions(hookRowState(*v))
		qualify(o, v.Stream)
	})
	qualifies(func(o origin, v *engine.StreamView) {
		o.of(&v.Name)
		v.Path = ""
		o.names(v.Hooks)
		for i := range v.Events {
			o.names(v.Events[i].Hooks)
		}
		o.needs(v.Permissions)
		v.Remote, v.RemoteState, v.Actions = o.Remote, o.State, o.actions(streamRowState(*v))
	})
}

func hookRowState(v engine.HookView) rowState {
	kind := routineRow
	if v.On != nil {
		kind = hookRow
	}
	return rowState{kind, v.Enabled, v.Trusted, v.TurnOn, v.Program != nil && len(v.Program.Secrets) > 0, v.Gaps > 0, v.CatchingUp != nil}
}

type RoutineChange struct {
	Routine string `json:"routine"`
	Kind    string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program; absent for an LLM routine (llm)."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether the routine runs on its schedule after the change\n(created routines start disabled; absent for deletes)."`
	Hook    bool   `json:"hook,omitempty" desc:"Hook is true when the change is to a hook (paused or resumed by name)."`
}

func (v *RoutineChange) qualify(o origin) {
	o.of(&v.Routine)
	v.Path = ""
}

type HookChange struct {
	Hook    string `json:"hook"`
	Kind    string `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program hook; absent for an LLM hook (llm)."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether it runs on its events after the change (added\nhooks start off; absent for deletes)."`
}

func (v *HookChange) qualify(o origin) {
	o.of(&v.Hook)
	v.Path = ""
}

func streamRowState(w engine.StreamView) rowState {
	return rowState{streamRow, w.Enabled, w.Trusted, !w.Trusted, w.Program != nil && len(w.Program.Secrets) > 0, false, false}
}

type StreamChange struct {
	Stream  string `json:"stream"`
	Watcher string `json:"watcher" desc:"Watcher is Stream under its former name, for apps from before streams."`
	Path    string `json:"path"`
	Enabled *bool  `json:"enabled,omitempty" desc:"Enabled is whether it may run after the change (absent for deletes)."`
}

func (c StreamChange) MarshalJSON() ([]byte, error) {
	type plain StreamChange
	c.Watcher = c.Stream
	return json.Marshal(plain(c))
}

type rowKind int

const (
	routineRow rowKind = iota
	hookRow
	streamRow
)

type rowState struct {
	kind                            rowKind
	enabled, trusted, turnOn, login bool
	gaps, catchingUp                bool
}

type rowAction struct {
	name     string
	commands [3]string
	toggle   bool
}

var rowActions = []rowAction{
	{"run", [3]string{"start", "", ""}, false},
	{"dry-run", [3]string{"run", "", ""}, false},
	{"stop", [3]string{"stop", "stop", ""}, false},
	{"turn-on", [3]string{"routines trust", "hooks trust", "streams trust"}, true},
	{"pause", [3]string{"routines pause", "hooks pause", "streams pause"}, true},
	{"resume", [3]string{"routines resume", "hooks resume", "streams resume"}, true},
	{"logs", [3]string{"routines logs", "hooks logs", ""}, false},
	{"report", [3]string{"routines report", "hooks report", ""}, false},
	{"fire", [3]string{"", "hooks fire", ""}, false},
	{"fire-dry-run", [3]string{"", "hooks fire", ""}, false},
	{"sign-in", [3]string{"auth login", "auth login", "auth login"}, false},
	{"catch-up", [3]string{"routines catch-up", "hooks catch-up", ""}, false},
	{"dismiss", [3]string{"routines dismiss", "hooks dismiss", ""}, false},
	{"edit", [3]string{"routines update", "hooks update", ""}, false},
	{"delete", [3]string{"routines delete", "hooks delete", "streams delete"}, false},
}

func (o origin) toggle(r rowState) string {
	switch {
	case o.Remote == "" && r.turnOn:
		return "turn-on"
	case r.enabled:
		return "pause"
	case o.Remote == "" || r.trusted:
		return "resume"
	}
	return ""
}

func (o origin) actions(r rowState) []string {
	var out []string
	for _, ra := range rowActions {
		command := ra.commands[r.kind]
		if command != "" && (!ra.toggle || ra.name == o.toggle(r)) && (ra.name != "sign-in" || r.login) && (ra.name != "dismiss" || r.gaps) &&
			(ra.name != "catch-up" || r.gaps && !r.catchingUp) &&
			(o.Remote == "" || o.State == runstatus.RemoteConnected && slices.Contains(remote.Commands(o.ReadOnly), command)) {
			out = append(out, ra.name)
		}
	}
	return out
}

func rowName(name string, state runstatus.RemoteState) string {
	if state != "" && state != runstatus.RemoteConnected {
		return name + " (last seen)"
	}
	return name
}

func permissionStateText(s permissions.Status) string {
	switch s {
	case permissions.Granted:
		return "granted"
	case permissions.Missing:
		return "not allowed"
	case permissions.Unknown:
		return "can't be checked"
	case permissions.Unsupported:
		return "not checked on this OS"
	default:
		return "not checked yet (the scheduler checks it)"
	}
}

func eachRunText(eachRun, window string) string {
	if eachRun == settings.EachRunStandsAlone {
		return "stands on its own (gaps within " + window + ")"
	}
	return "replaces the last"
}

func writeTable(w io.Writer, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	return tw.Flush()
}

func kindCell(kind string) string { return cmp.Or(kind, string(engine.KindLLM)) }

func lastRunCell(l *runstatus.Run) string {
	if l == nil {
		return "-"
	}
	return fmt.Sprintf("%s %s", l.Outcome, l.StartedAt.Local().Format("Mon Jan 2 15:04"))
}
