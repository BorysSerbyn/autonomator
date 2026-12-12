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

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type RoutineInfo struct {
	Name          string                        `json:"name"`
	Remote        string                        `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState         `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Kind          string                        `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program; absent for an LLM routine (llm)."`
	Path          string                        `json:"path" desc:"Path is its file: an LLM routine's .prompt file, a program's\ndescription file (in the app's copy)."`
	Description   string                        `json:"description,omitempty" desc:"Description is what its file says it does."`
	Servers       []string                      `json:"servers"`
	Tools         []string                      `json:"tools"`
	Model         string                        `json:"model,omitempty" desc:"Model is the routine's model as written in its file (empty: the backend's default)."`
	Enabled       bool                          `json:"enabled"`
	Schedule      string                        `json:"schedule,omitempty" desc:"Schedule is the cron schedule; absent for routines run only by hand."`
	ScheduleText  string                        `json:"scheduleText,omitempty" desc:"ScheduleText is the schedule in plain words (\"At 09:20, Monday through Friday\")."`
	Staleness     string                        `json:"staleness,omitempty"`
	Timeout       string                        `json:"timeout"`
	EachRun       string                        `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun is how its runs relate: supersedes-previous (a run that works\nmakes earlier failures irrelevant) or stands-alone (each run's result\nis its own: one that didn't succeed is a gap); absent from an older core."`
	CatchUpWindow string                        `json:"catchUpWindow,omitempty" desc:"CatchUpWindow is how far back an occurrence can be a gap (stands-alone only)."`
	Gaps          int                           `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (stands-alone only), as run status has them."`
	CatchingUp    *runstatus.CatchingUp         `json:"catchingUp,omitempty" desc:"CatchingUp is its catch-up while one runs, as run status has it."`
	Effort        string                        `json:"effort" desc:"Effort is the routine's effort setting (\"default\" leaves it to the\nbackend); empty for a program."`
	Folder        string                        `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder; a\nprogram's data folder); frontends can filter routines by it."`
	Session       string                        `json:"session" desc:"Session is \"save\" when runs keep their agent CLI session, else\n\"discard\"; empty for a program."`
	BuiltinTools  []string                      `json:"builtinTools" desc:"BuiltinTools are the agent CLI built-in tools its runs may use."`
	Trusted       bool                          `json:"trusted" desc:"Trusted is whether it may run for real (what it can reach is what I\ntrusted, and so is each app or stream it depends on); Untrusted says why\nnot."`
	Untrusted     string                        `json:"untrusted,omitempty"`
	TurnOn        bool                          "json:\"turnOn,omitempty\" desc:\"TurnOn is true while turning it on (`routines trust <name> --yes\\n--resume`) has something to do: it, or an app it depends on, isn't\\ntrusted, or it's paused with a schedule. Frontends offer Turn On… while it is.\""
	AgentModel    string                        `json:"agentModel,omitempty" desc:"AgentModel and AgentEffort are the model and effort as the configured\nbackend's agent CLI takes them (claude --model/--effort; codex --model and\nmodel_reasoning_effort), worked out by the core so frontends never\ntranslate; empty means the CLI's default."`
	AgentEffort   string                        `json:"agentEffort,omitempty"`
	Next          *time.Time                    `json:"next,omitempty" desc:"Next is the next scheduled run (absent when disabled or manual-only)."`
	LastRun       *runstatus.Run                `json:"lastRun,omitempty" desc:"LastRun is the latest outcome from run status."`
	Health        runstatus.Health              `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health and Summary are its own verdict and its state in a few words,\nas run status has them (a remote's, as its last status had them)."`
	Summary       string                        `json:"summary,omitempty"`
	Running       bool                          `json:"running,omitempty" desc:"Running is true while a run of it is going, as run status has it\n(never on a remote that isn't connected)."`
	Actions       []string                      "json:\"actions,omitempty\" jsonschema:\"enum=run,enum=dry-run,enum=stop,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind program`).\""
	Program       *engine.ProgramInfo           `json:"program,omitempty" desc:"Program is a program's own: what runs and with what."`
	Permissions   []engine.PermissionDependency `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it before it can work: its plugins' for an\nLLM routine, its own for a program (what declares each, and what the scheduler last found); absent when none."`
	Apps          []engine.AppDependency        `json:"apps,omitempty" desc:"Apps are the apps it needs running: its plugins' for an LLM routine,\nits own for a program; a run opens them first. Absent when none."`
}

func (r RoutineInfo) rowState() rowState {
	return rowState{routineRow, r.Enabled, r.Trusted, r.TurnOn, r.Program != nil && len(r.Program.Secrets) > 0, r.Gaps > 0, r.CatchingUp != nil}
}

func (r *RoutineInfo) qualify(o origin) {
	o.standing(r.Name, &r.Health, &r.Summary, &r.Running)
	o.of(&r.Name)
	o.run(r.LastRun)
	o.needs(r.Permissions)
	r.Path, r.Folder = "", ""
	r.Remote, r.RemoteState, r.Actions = o.Remote, o.State, o.actions(r.rowState())
}

type RoutineDetail struct {
	RoutineInfo
	Source  string          `json:"source" desc:"Source is its file as written: an LLM routine's frontmatter and\nprompt, a program's description file."`
	GapList []runstatus.Gap `json:"gapList,omitempty" desc:"GapList are its gaps, oldest first (each-run stands-alone): each\noccurrence, why it's a gap, and its run."`
}

func (v *RoutineDetail) qualify(o origin) {
	v.RoutineInfo.qualify(o)
	o.gaps(v.GapList)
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

type HookInfo struct {
	Name          string                        `json:"name"`
	Remote        string                        `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState         `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Kind          string                        `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program hook; absent for an LLM hook (llm)."`
	Path          string                        `json:"path" desc:"Path is its file: its prompt, or its program's description file (in\nthe app's copy)."`
	Description   string                        `json:"description,omitempty"`
	On            hooks.On                      `json:"on" desc:"On is what it acts on: a stream's events, of one type (or every\ntype), with the type's label as its stream declares it."`
	Batch         bool                          `json:"batch,omitempty" desc:"Batch (an LLM hook's) gives one run every event that waited for it."`
	Enabled       bool                          `json:"enabled"`
	Staleness     string                        `json:"staleness"`
	Timeout       string                        `json:"timeout"`
	Rate          int                           `json:"rate" desc:"Rate is how many runs it may start in any hour."`
	EachRun       string                        `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun, CatchUpWindow and Gaps are as a routine's row has them."`
	CatchUpWindow string                        `json:"catchUpWindow,omitempty"`
	Gaps          int                           `json:"gaps,omitempty"`
	CatchingUp    *runstatus.CatchingUp         `json:"catchingUp,omitempty" desc:"CatchingUp is its catch-up while one runs, as run status has it."`
	Folder        string                        `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder)."`
	Trusted       bool                          `json:"trusted" desc:"Trusted is whether it may run for real (what it reaches and acts on\nis what I trusted, and so is each app or stream it depends on);\nUntrusted says why not."`
	Untrusted     string                        `json:"untrusted,omitempty"`
	TurnOn        bool                          "json:\"turnOn,omitempty\" desc:\"TurnOn is true while turning it on (`hooks trust <hook> --yes\\n--resume`) has something to do: it's off, or it, its stream or an app\\nit depends on isn't trusted. Frontends offer Turn On… while it is.\""
	Problem       string                        `json:"problem,omitempty" desc:"Problem is why it can't run while it's on (its stream missing,\nuntrusted or failing, ...); empty when it can."`
	Servers       []string                      `json:"servers,omitempty" desc:"Servers, Tools, BuiltinTools and Model are an LLM hook's, as an LLM\nroutine's: BuiltinTools are the agent CLI built-in tools its runs may use."`
	Tools         []string                      `json:"tools,omitempty"`
	BuiltinTools  []string                      `json:"builtinTools,omitempty"`
	Model         string                        `json:"model,omitempty"`
	Program       *engine.ProgramInfo           `json:"program,omitempty" desc:"Program is a program hook's own: what runs and with what."`
	LastRun       *runstatus.Run                `json:"lastRun,omitempty" desc:"LastRun is its latest outcome from run status."`
	Health        runstatus.Health              `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health and Summary are its own verdict and its state in a few words,\nas run status has them (a remote's, as its last status had them)."`
	Summary       string                        `json:"summary,omitempty"`
	Running       bool                          `json:"running,omitempty" desc:"Running is true while a run of it is going, as run status has it\n(never on a remote that isn't connected)."`
	Actions       []string                      "json:\"actions,omitempty\" jsonschema:\"enum=run,enum=dry-run,enum=stop,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind hook`).\""
	Permissions   []engine.PermissionDependency `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it before it can work: its\naction's (an LLM hook's plugins', a program hook's own) and its\nstream's, with what declares each and what the scheduler last found;\nabsent when none."`
	Apps          []engine.AppDependency        `json:"apps,omitempty" desc:"Apps are the apps its action needs running; a run opens them first.\nAbsent when none."`
}

func (r HookInfo) rowState() rowState {
	return rowState{hookRow, r.Enabled, r.Trusted, r.TurnOn, r.Program != nil && len(r.Program.Secrets) > 0, r.Gaps > 0, r.CatchingUp != nil}
}

func (r *HookInfo) qualify(o origin) {
	o.standing(r.Name, &r.Health, &r.Summary, &r.Running)
	o.of(&r.Name)
	o.of(&r.On.Stream)
	o.run(r.LastRun)
	o.needs(r.Permissions)
	r.Path, r.Folder = "", ""
	r.Remote, r.RemoteState, r.Actions = o.Remote, o.State, o.actions(r.rowState())
}

func (d *HookDetail) UnmarshalJSON(b []byte) error {
	type plain HookDetail
	return former.Unmarshal(b, (*plain)(d))
}

type HookDetail struct {
	HookInfo
	Source  string          `json:"source" desc:"Source is its file as written."`
	Stream  *StreamInfo     `json:"stream,omitempty" desc:"Stream is the stream it listens to (absent when there's none by\nthat name)."`
	GapList []runstatus.Gap `json:"gapList,omitempty" desc:"GapList are its gaps, as a routine's detail has them."`
}

func (d *HookDetail) qualify(o origin) {
	d.HookInfo.qualify(o)
	o.gaps(d.GapList)
	if d.Stream != nil {
		d.Stream.qualify(o)
	}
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

type StreamInfo struct {
	Name        string                        `json:"name"`
	Remote      string                        `json:"remote,omitempty"`
	RemoteState runstatus.RemoteState         `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Path        string                        `json:"path"`
	Description string                        `json:"description,omitempty"`
	Mode        former.StreamMode             `json:"mode" jsonschema:"enum=poll,enum=live" desc:"Mode is poll (run every interval: a discrete stream) or live (one\nlong-lived process that prints events as they happen)."`
	Interval    string                        `json:"interval,omitempty" desc:"Interval and Timeout are a poll stream's: how often it runs, and how\nlong one poll may take."`
	Timeout     string                        `json:"timeout,omitempty"`
	Executable  string                        `json:"executable" desc:"Executable is the app's copy, the one that runs; Checksum its SHA-256\n(trust is keyed to it)."`
	Checksum    string                        `json:"checksum,omitempty"`
	Args        []string                      `json:"args"`
	Secrets     []engine.ProgramSecret        `json:"secrets"`
	Enabled     bool                          `json:"enabled" desc:"Enabled is false while it's paused."`
	Trusted     bool                          `json:"trusted"`
	Untrusted   string                        `json:"untrusted,omitempty"`
	Hooks       []string                      `json:"hooks" desc:"Hooks are the hooks that listen to it; it runs while one of them is\non (and it's trusted and not paused)."`
	LastPollAt  *time.Time                    `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event."`
	StartedAt   *time.Time                    `json:"startedAt,omitempty"`
	LastEventAt *time.Time                    `json:"lastEventAt,omitempty"`
	Error       string                        `json:"error,omitempty" desc:"Error is why its last poll failed or a live stream last ended early\n(cleared once it works again, or a permission it needs changes), and\nErrorAt when."`
	ErrorAt     *time.Time                    `json:"errorAt,omitempty"`
	Permissions []engine.PermissionDependency `json:"permissions,omitempty" desc:"Permissions are what the OS must allow it, as its file declares, with\nwhat the scheduler last found: it isn't started while one isn't\ngranted. Absent when none."`
	Apps        []engine.AppDependency        `json:"apps,omitempty" desc:"Apps are the apps it needs running: while one isn't, the hooks\nlistening to it hear nothing. Absent when none."`
	Held        string                        `json:"held,omitempty" desc:"Held says an app it needs is held closed, and by what: it's stopped\nuntil they're done, and that isn't an error (Error is absent meanwhile)."`
	Actions     []string                      "json:\"actions,omitempty\" jsonschema:\"enum=turn-on,enum=pause,enum=resume,enum=sign-in,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind stream`).\""
	Events      []engine.StreamEvent          `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and the hooks that act on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	Hint        string                        `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events): never a problem."`
}

func (w StreamInfo) rowState() rowState {
	return rowState{streamRow, w.Enabled, w.Trusted, !w.Trusted, len(w.Secrets) > 0, false, false}
}

func (w *StreamInfo) qualify(o origin) {
	o.of(&w.Name)
	w.Path = ""
	o.names(w.Hooks)
	for i := range w.Events {
		o.names(w.Events[i].Hooks)
	}
	o.needs(w.Permissions)
	w.Remote, w.RemoteState, w.Actions = o.Remote, o.State, o.actions(w.rowState())
}

type StreamDetail struct {
	StreamInfo
	Source string `json:"source"`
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

func viewOf(cmd *cobra.Command, a *engine.App, status *runstatus.Status, x *engine.Hook) engine.HookView {
	f := a.HookView(x, status)
	if f.Readiness.ConfigErr != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s: %v\n", x.Name(), f.Readiness.ConfigErr)
	}
	return f
}

func eachRunOf(c engine.RunConfig) (eachRun, window string) {
	if !c.StandsAlone {
		return settings.EachRunSupersedes, ""
	}
	return settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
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
