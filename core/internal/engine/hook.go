package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/former"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type action interface {
	Kind() Kind
	approval(a *App) (trust.Approval, error)
	dependencies(a *App) Dependencies
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *Readiness)
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*routines.Routine, *routines.Set)
	program() *programs.Program
	undeclaredOutcome() bool
}

var slept = sysenv.Slept

type Hook struct {
	file
	trigger trigger
	action  action
}

func routineOf(x interface {
	file
	action
}) *Hook {
	return &Hook{file: x, trigger: onSchedule{}, action: x}
}

func hookOf(h hooks.Hook, set *routines.Set) *Hook {
	t := &onEvents{h: h}
	x := &Hook{file: t, trigger: t}
	if h.Prompt != nil {
		if set == nil {
			set = &routines.Set{Partials: map[string]string{}}
		}
		x.action = &llmRoutine{r: *h.Prompt, set: set}
	} else {
		x.action = &program{p: *h.Program}
	}
	return x
}

func init() {
	hookStore.load = folderLoad(hookStore, hooks.In, func(l Layout) func(hooks.Hook) Installation {
		partials, err := routines.Load(l.Routines())
		if err != nil {
			partials = nil
		}
		return func(h hooks.Hook) Installation { return hookOf(h, partials) }
	})
	hookStore.add = func(a *App, name, from string, replace bool) (string, error) {
		h, err := a.AddHook(name, from, replace)
		return h.Path, err
	}
}

func (h *Hook) Kind() Kind { return h.action.Kind() }

func (h *Hook) IsHook() bool { return hookGroup(h.Store().Group) }

func (h *Hook) secrets() []programs.Secret { return h.action.secrets() }

func (h *Hook) Prompt() *routines.Routine { r, _ := h.action.prompt(); return r }

func (h *Hook) Program() *programs.Program { return h.action.program() }

func (h *Hook) subject() subject { return subjectOf(h.Store(), h.Name(), h.Kind()) }

func (h *Hook) key(field string) string { return h.Store().Key(h.Name(), field) }

func (h *Hook) problems(a *App, action []node) []problem.Problem {
	ps := h.action.problems(a)
	if p := conflictIn(action); p != nil {
		ps = append(ps, *p)
	}
	return append(ps, h.trigger.problems(a, true)...)
}

func (h *Hook) Dependencies(a *App) Dependencies {
	return append(h.action.dependencies(a), h.trigger.dependencies()...)
}

func (h *Hook) walk(a *App) (all, action []node) {
	all = h.Dependencies(a).walk(a)
	if end := slices.IndexFunc(all, func(n node) bool { return slices.Contains(h.trigger.dependencies(), n.row) }); end >= 0 {
		return all, all[:end]
	}
	return all, all
}

func (h *Hook) aboutStream(p problem.Problem) string {
	if t := h.trigger.approval(); t == nil || !slices.Equal(p.By, []DependentView{Stream{t.Stream}.Declarer()}) {
		return ""
	}
	return strings.TrimPrefix(p.Text, "its stream ")
}

func (h *Hook) approval(a *App) (trust.Approval, error) {
	ap, err := h.action.approval(a)
	ap.Trigger = h.trigger.approval()
	return ap, err
}

func (h *Hook) WriteWarning(writes []string) string { return h.trigger.writeWarning(writes) }

type HookView struct {
	Name          string                `json:"name"`
	Remote        string                `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Kind          string                `json:"kind,omitempty" jsonschema:"enum=llm,enum=program" desc:"Kind is program for a program (a routine or a hook); absent for an LLM one (llm). A hook has On."`
	Path          string                `json:"path" desc:"Path is its file: an LLM routine's or hook's prompt, a program's\ndescription file (in the app's copy)."`
	Description   string                `json:"description,omitempty" desc:"Description is what its file says it does."`
	Source        string                `json:"source,omitempty" desc:"Source is its file as written (show)."`
	On            *hooks.On             `json:"on,omitempty" desc:"On is what a hook acts on: a stream's events, of one type (or every\ntype), with the type's label as its stream declares it."`
	Batch         bool                  `json:"batch,omitempty" desc:"Batch (an LLM hook's) gives one run every event that waited for it."`
	Stream        *StreamView           `json:"stream,omitempty" desc:"Stream is a hook's stream (show, and the trust review: trusting the\nhook trusts it too while it isn't trusted)."`
	Servers       []string              `json:"servers"`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools" desc:"BuiltinTools are the agent CLI built-in tools its runs may use."`
	Plugins       map[string]any        `json:"plugins,omitempty" desc:"Plugins are its settings for the plugins that read them, in a trust review."`
	Model         string                `json:"model,omitempty" desc:"Model is its model as written in its file (empty: the backend's default)."`
	Enabled       bool                  `json:"enabled"`
	Schedule      string                `json:"schedule,omitempty" desc:"Schedule is a routine's cron schedule; absent for one run only by hand."`
	ScheduleText  string                `json:"scheduleText,omitempty" desc:"ScheduleText is the schedule in plain words (\"At 09:20, Monday through Friday\")."`
	Staleness     string                `json:"staleness,omitempty"`
	Timeout       string                `json:"timeout"`
	Rate          int                   `json:"rate,omitempty" desc:"Rate is how many runs a hook may start in any hour."`
	EachRun       string                `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun is how its runs relate: supersedes-previous (a run that works\nmakes earlier failures irrelevant) or stands-alone (each run's result\nis its own: one that didn't succeed is a gap); absent from an older core."`
	CatchUpWindow string                `json:"catchUpWindow,omitempty" desc:"CatchUpWindow is how far back an occurrence can be a gap (stands-alone only)."`
	Gaps          int                   `json:"gaps,omitempty" desc:"Gaps is how many gaps it has (stands-alone only), as run status has them."`
	GapList       []runstatus.Gap       `json:"gapList,omitempty" desc:"GapList are its gaps, oldest first (each-run stands-alone, show): each\noccurrence, why it's a gap, and its run."`
	CatchingUp    *runstatus.CatchingUp `json:"catchingUp,omitempty" desc:"CatchingUp is its catch-up while one runs, as run status has it."`
	Effort        string                `json:"effort" desc:"Effort is its effort setting (\"default\" leaves it to the\nbackend); empty for a program."`
	Folder        string                `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder; a\nprogram's data folder); frontends can filter by it."`
	Session       string                `json:"session" desc:"Session is \"save\" when runs keep their agent CLI session, else\n\"discard\"; empty for a program."`
	AgentModel    string                `json:"agentModel,omitempty" desc:"AgentModel and AgentEffort are the model and effort as the configured\nbackend's agent CLI takes them (claude --model/--effort; codex --model and\nmodel_reasoning_effort), worked out by the core so frontends never\ntranslate; empty means the CLI's default."`
	AgentEffort   string                `json:"agentEffort,omitempty"`
	Trusted       bool                  `json:"trusted" desc:"Trusted is whether it may run for real: what it can reach is what I\ntrusted, and so is each app or stream it depends on (in a trust\nreview, Also is empty); Untrusted says why not."`
	Untrusted     string                `json:"untrusted,omitempty"`
	Changes       []string              `json:"changes,omitempty" desc:"Changes since it was last trusted, in a trust review."`
	TurnOn        bool                  "json:\"turnOn,omitempty\" desc:\"TurnOn is true while turning it on (`routines trust <name> --yes\\n--resume`, `hooks trust`) has something to do: it, its stream or an app\\nit depends on isn't trusted, or it's off (a routine: paused with a\\nschedule). Frontends offer Turn On… while it is.\""
	Resumed       bool                  `json:"resumed,omitempty" desc:"Resumed is true when trusting with --resume turned it on."`
	Problem       string                `json:"problem,omitempty" desc:"Problem is why it can't run while it's on (a hook's stream missing,\nuntrusted or failing, its settings broken, ...); empty when it can."`
	Next          *time.Time            `json:"next,omitempty" desc:"Next is a routine's next scheduled run (absent when disabled or manual-only)."`
	LastRun       *runstatus.Run        `json:"lastRun,omitempty" desc:"LastRun is the latest outcome from run status."`
	Health        runstatus.Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none" desc:"Health and Summary are its own verdict and its state in a few words,\nas run status has them (a remote's, as its last status had them)."`
	Summary       string                `json:"summary,omitempty"`
	Running       bool                  `json:"running,omitempty" desc:"Running is true while a run of it is going, as run status has it\n(never on a remote that isn't connected)."`
	Actions       []string              "json:\"actions,omitempty\" jsonschema:\"enum=run,enum=dry-run,enum=stop,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete\" desc:\"Actions are what this core takes on it now (sign-in: `auth login <name> --kind program|hook`).\""
	Program       *ProgramInfo          `json:"program,omitempty" desc:"Program is a program's own: what runs and with what (by checksum)."`
	CheckedTools  []llm.CheckedTool     `json:"checkedTools,omitempty" desc:"CheckedTools are its allowlisted tools with the server offering each and\nwhether it's read-only, in a trust review (absent when its servers\ncouldn't be reached)."`
	ToolsError    string                `json:"toolsError,omitempty" desc:"ToolsError says why its tools couldn't be checked (e.g. a server needs\na sign-in)."`
	Also          []string              `json:"also,omitempty" desc:"Also are what trusting it trusts too, in a trust review: its stream,\nthe apps it needs or turns off (\"stream keys\", \"app photos\")."`
	AlsoApps      []AppView             `json:"alsoApps,omitempty" desc:"AlsoApps are the apps in Also, as apps trust gives them: the scripts\n(by checksum) that trusting it lets run."`
	Warnings      []string              `json:"warnings,omitempty" desc:"Warnings are what to weigh before trusting it (an LLM hook with write\ntools acts on outside event data), and what couldn't be worked out."`
	SignIns       []SignInView          `json:"signIns,omitempty" desc:"SignIns are the sign-ins it still needs before it works, in a trust\nreview: its servers', its own secrets', and its stream's."`
	Holds         []AppView             `json:"holds,omitempty" desc:"Holds are the apps it holds closed while it runs, in a trust review:\nquit with their stop scripts first, and opened again after its run if\nthey were running. Trusting it covers them."`
	Permissions   []PermissionView      "json:\"permissions,omitempty\" desc:\"Permissions are what the OS must allow it before it works: an LLM\\none's plugins', a program's own, a hook's action's and its stream's,\\neach with what declares it and what the scheduler last found\\n(`permissions request <permission>` asks for one); while one isn't\\ngranted it doesn't run. Absent when none.\""
	Apps          []AppView             `json:"apps,omitempty" desc:"Apps are the apps its action needs running: its plugins' for an LLM\none, its own for a program; a run opens them first. Absent when none."`
}

func (v *HookView) UnmarshalJSON(b []byte) error {
	type plain HookView
	return former.Unmarshal(b, (*plain)(v))
}

func (h *Hook) View(a *App, status *runstatus.Status, now time.Time) HookView {
	rd := a.Assess(h)
	needed, _ := appsIn(rd.action)
	entry := status.Entry(h.Name())
	v := HookView{Name: h.Name(), Kind: h.Kind().Written(), Path: h.Path(), Description: h.Description(),
		Servers: []string{}, Tools: []string{}, BuiltinTools: []string{}, Permissions: a.permissionViews(h, rd.all), Apps: appViews(a, needed),
		TurnOn: a.needsTurnOn(h, rd.all), LastRun: entry.LastRun, Health: entry.Health, Summary: entry.Summary, Running: entry.Running}
	c := rd.Config
	switch {
	case rd.ConfigErr != nil:
		v.Problem = rd.ConfigErr.Error()
	case rd.TrustErr != nil:
		v.Problem = rd.TrustErr.Error()
	default:
		v.Untrusted = cmp.Or(rd.Untrusted, untrustedDependency(rd.Problems))
		v.Trusted = v.Untrusted == ""
	}
	v.Enabled, v.Timeout, v.Folder = c.Enabled, settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun, v.CatchUpWindow = settings.EachRunSupersedes, ""
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
		v.Gaps, v.CatchingUp = entry.Gaps, entry.CatchingUp
	}
	if p := h.Program(); p != nil {
		v.Program = a.ProgramInfo(*p)
	}
	if r := h.Prompt(); r != nil {
		v.Servers, v.Tools, v.Model, v.Session = append(v.Servers, r.Servers...), append(v.Tools, r.Tools...), r.Model, "discard"
		if lc, err := a.LLMConfig(*r); err == nil {
			v.Effort, v.Folder, v.BuiltinTools = lc.Effort, lc.Folder, append(v.BuiltinTools, lc.BuiltinTools...)
			if lc.SaveSession {
				v.Session = "save"
			}
		}
		if b, err := a.Backend(); err == nil {
			var err error
			if v.AgentModel, err = b.AgentModel(r.Model); err != nil {
				v.Warnings = append(v.Warnings, err.Error())
			}
		}
		if v.Effort != "default" {
			v.AgentEffort = v.Effort
		}
	}
	h.trigger.describe(a, &v, rd, now)
	return v
}

type TurnOn struct {
	Resumes   bool
	Ask, Done string
}

func (a *App) TurnOn(x *Hook, c RunConfig) TurnOn {
	t, _ := x.trigger.turnOn(a, x, c)
	return TurnOn{Resumes: t.resumes, Ask: t.ask, Done: t.done}
}

func (a *App) needsTurnOn(x *Hook, all []node) bool {
	if why, err := a.Untrusted(x); err != nil || why != "" || len(untrustedIn(a, all)) > 0 {
		return true
	}
	c, err := a.RunConfig(x)
	if err != nil {
		return true
	}
	t, _ := x.trigger.turnOn(a, x, c)
	return t.needed
}

func untrustedDependency(ps []problem.Problem) string {
	if i := slices.IndexFunc(ps, func(p problem.Problem) bool { return p.Untrusted != "" }); i >= 0 {
		return ps[i].Text
	}
	return ""
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	subject      subject
	id           string
	note         func(func(*runstatus.Run))
	trustCommand string
	inherit      []*os.File
}

type RunResult struct {
	Kind    Kind
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (a *App) All(kinds ...Kind) ([]*Hook, []Broken, error) {
	installations, broken, err := a.group(GroupRoutines)
	all := as[*Hook](installations)
	if len(kinds) == 0 || err != nil {
		return all, broken, err
	}
	return slices.DeleteFunc(all, func(x *Hook) bool { return !slices.Contains(kinds, x.Kind()) }),
		slices.DeleteFunc(broken, func(b Broken) bool { return !slices.Contains(kinds, b.Kind) }), nil
}

func (a *App) Find(name string) (*Hook, error) { return a.FindIn(GroupRoutines, name) }

func (a *App) FindHook(name string) (*Hook, error) { return a.FindIn(GroupHooks, name) }

func (a *App) FindIn(group, name string) (*Hook, error) { return findAs[*Hook](a, group, name) }

func (a *App) Hooks() ([]*Hook, []Broken, error) {
	installations, broken, err := a.group(GroupHooks)
	return as[*Hook](installations), broken, err
}

func (a *App) FindAny(name string) (*Hook, error) {
	g := GroupRoutines
	if hookStore.Exists(a.Layout, name) {
		g = GroupHooks
	}
	return a.FindIn(g, name)
}

func (a *App) runnables() ([]*Hook, error) {
	var out []*Hook
	for _, g := range runGroups {
		installations, _, err := a.group(g)
		if err != nil {
			return nil, err
		}
		out = append(out, as[*Hook](installations)...)
	}
	return out, nil
}

func (a *App) labeledOn(t *trust.Trigger) *hooks.On {
	if t == nil {
		return nil
	}
	on := a.LabeledOn(hooks.On{Stream: t.Stream, Type: t.Type})
	return &on
}

func (a *App) LabeledOn(on hooks.On) hooks.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if w, err := a.FindStream(on.Stream); err == nil {
		on.Label, _ = w.Label(on.Type)
	}
	return on
}

func (a *App) CheckOn(on hooks.On) error {
	w, err := a.FindStream(on.Stream)
	if err != nil || on.Type == "" || w.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the stream %s prints: it declares %s", on.Type, on.Stream, declaredText(w))
}

func (a *App) AddHook(name, from string, replace bool) (hooks.Hook, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return hooks.Hook{}, err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil {
		return hooks.Hook{}, err
	}
	if p := a.NoModel(); p != nil && parsed.Prompt != nil {
		return hooks.Hook{}, p.Err()
	}
	if err := a.CheckOn(parsed.On); err != nil {
		return hooks.Hook{}, err
	}
	if parsed.Program != nil {
		if err := a.secretNameFree(name, hookStore.Noun, parsed.Program.Secrets); err != nil {
			return hooks.Hook{}, err
		}
	}
	return add(a, hookStore, hooks.In(a.Layout.Hooks()), name, from, replace, parsed.Settings())
}

func (a *App) CheckHookTools(ctx context.Context, name, from string) (warning string, err error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return "", err
	}
	parsed, err := hooks.Parse(name, from, string(raw))
	if err != nil || parsed.Prompt == nil {
		return "", err
	}
	return a.checkTools(ctx, *parsed.Prompt)
}

func declaredText(w streams.Stream) string {
	parts := make([]string, len(w.Events))
	for i, e := range w.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}
