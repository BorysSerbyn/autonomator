package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type action interface {
	approval(a *App) (trust.Approval, error)
	dependencies(a *App) Dependencies
	secrets() []programs.Secret
	config(a *App, vals settings.Values, data string, c *RunConfig) error
	problems(a *App) []problem.Problem
	check(ctx context.Context, a *App, rd *Readiness)
	run(ctx context.Context, a *App, rc runContext) (*RunResult, error)
	prompt() (*prompts.Prompt, *prompts.Set)
	program() *programs.Program
	undeclaredOutcome() bool
	unusable(a *App) *problem.Problem
	memories() bool
	called() string
	stopGrace() time.Duration
	describe(a *App, v *RoutineView)
	inspect(ctx context.Context, a *App, x *Routine, v *RoutineView)
}

var slept = sysenv.Slept

type Routine struct {
	r       routines.Routine
	trigger trigger
	action  action
}

func routineOf(r routines.Routine, set *prompts.Set) *Routine {
	x := &Routine{r: r, trigger: onSchedule{}}
	if r.On != nil {
		x.trigger = &onEvents{name: r.Name, on: *r.On, batch: r.Batch}
	}
	if r.Prompt != nil {
		if set == nil {
			set = &prompts.Set{Partials: map[string]string{}}
		}
		x.action = &llmRoutine{p: *r.Prompt, set: set}
	} else {
		x.action = &program{p: *r.Program}
	}
	return x
}

var routineFiles = routines.Files

type routineStore struct{ place }

func (s *routineStore) load(l Layout) ([]Installation, []Broken, error) {
	partials, err := prompts.Load(l.Routines())
	if err != nil {
		return nil, nil, err
	}
	set, err := routines.In(l.Routines()).Load()
	return folderLoad(set, err, func(r routines.Routine) Installation { return routineOf(r, partials) })
}

func (s *routineStore) add(a *App, name, from string, replace bool) (string, error) {
	r, _, err := a.AddRoutine(context.Background(), name, from, replace)
	return r.Path, err
}

func (s *routineStore) remove(l Layout, name string) (string, error) {
	return routines.In(l.Routines()).Delete(name)
}

func (s *routineStore) data(l Layout, name string) string { return l.RoutineData(name) }

func (s *routineStore) forget(a *App, name string) error { return a.Memories().Forget(name) }

func (s *routineStore) deleted(l Layout, name, path string) string {
	return fmt.Sprintf("Deleted the routine %s (%s) and its settings (its data folder %s is kept).", name, path, l.RoutineData(name))
}

func (s *routineStore) installed(id, name, path string) string {
	return fmt.Sprintf("Installed %s as the routine %q (%s), paused and not trusted.\n"+
		"Turn it on (trust it, and what it depends on): "+product.Command+" routines trust %s --resume", id, name, path, name)
}

func (s *routineStore) Read(t *templates.Template, path, text string) error {
	r, err := routines.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	if err := routines.RequireOutcome(r); err != nil {
		return err
	}
	t.Describe(r.Description)
	t.Model = r.Prompt != nil
	if r.On != nil {
		t.On = r.On.Type
		t.Brings(Streams.Noun(), r.On.Stream)
	}
	if r.Program != nil {
		t.Executables = []string{programs.ExecutableBeside(path, text)}
		t.Brings(Apps.Noun(), templates.AppNames(*r.Program)...)
	}
	return nil
}

func (s *routineStore) missing(a *App, name string, have []string) error {
	switch {
	case Streams.Exists(a.Layout, name):
		return fmt.Errorf("%s is a stream, not a routine (`%s streams show %s`)", name, product.Command, name)
	case Apps.Exists(a.Layout, name):
		return fmt.Errorf("%s is an app, not a routine (`%s apps show %s`)", name, product.Command, name)
	case len(have) == 0:
		return fmt.Errorf("no routine %q: there are no routines installed", name)
	}
	return fmt.Errorf("no routine %q (have: %s)", name, strings.Join(have, ", "))
}

func (x *Routine) Name() string                 { return x.r.Name }
func (x *Routine) Path() string                 { return x.r.Path }
func (x *Routine) Description() string          { return x.r.Description }
func (x *Routine) Source() string               { return x.r.Source }
func (x *Routine) Settings() []settings.Setting { return x.r.Settings(x.key("")) }
func (x *Routine) Store() Store                 { return Routines }

func (x *Routine) secrets() []programs.Secret { return x.action.secrets() }

func (x *Routine) Prompt() *prompts.Prompt { p, _ := x.action.prompt(); return p }

func (x *Routine) Program() *programs.Program { return x.action.program() }

func (x *Routine) key(field string) string { return Routines.Key(x.Name(), field) }

func (x *Routine) problems(a *App, action []node) (stopping, failing []problem.Problem) {
	stopping = x.action.problems(a)
	if p := conflictIn(action); p != nil {
		stopping = append(stopping, *p)
	}
	more, failing := x.trigger.problems(a)
	return append(stopping, more...), failing
}

func (x *Routine) Dependencies(a *App) Dependencies {
	return append(x.action.dependencies(a), x.trigger.dependencies()...)
}

func (x *Routine) walk(a *App) (all, action []node) {
	return x.Dependencies(a).walk(a), x.action.dependencies(a).walk(a)
}

func (x *Routine) approval(a *App) (trust.Approval, error) {
	ap, err := x.action.approval(a)
	ap.Trigger = x.trigger.approval()
	return ap, err
}

func (x *Routine) WriteWarning(writes []string) string { return x.trigger.writeWarning(writes) }

func (x *Routine) Try(a *App) string { return x.trigger.try(a, x.Name()) }

type RoutineView struct {
	runstatus.Routine
	Remote        string                `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Called        string                `json:"called" desc:"Called is what its action is, in a word: prompt or program (for showing;\nwhat it can do is its actions)."`
	Path          string                `json:"path" desc:"Path is its file in the app's folder: its routine.prompt, or a\nprogram's routine.yaml."`
	Description   string                `json:"description,omitempty" desc:"Description is what its file says it does."`
	Source        string                `json:"source,omitempty" desc:"Source is its file as written (show)."`
	On            *routines.On          `json:"on,omitempty" desc:"On is what it acts on when it runs on events: a stream's events, of one\ntype (or every type), with the type's label as its stream declares it.\nAbsent for one on a schedule (or by hand)."`
	When          string                `json:"when" desc:"When says what sets it off, in words: its schedule (\"At 09:20, Monday\nthrough Friday\"), \"By hand\", or its events (\"When End key pressed (from\nkeys)\")."`
	EachRunText   string                `json:"eachRunText,omitempty" desc:"EachRunText says EachRun in words."`
	RateText      string                `json:"rateText,omitempty" desc:"RateText says Rate in words."`
	StalenessText string                `json:"stalenessText,omitempty" desc:"StalenessText says Staleness in words."`
	WontRun       string                `json:"wontRun,omitempty" desc:"WontRun says, while a permission it needs isn't allowed, that it won't\nrun until it is."`
	Batch         bool                  `json:"batch,omitempty" desc:"Batch (a prompt's on events) gives one run every event that waited for it."`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools" desc:"BuiltinTools are the agent CLI built-in tools its runs may use."`
	Plugins       map[string]any        `json:"plugins,omitempty" desc:"Plugins are its settings for the plugins that read them, in a trust review."`
	Model         string                `json:"model,omitempty" desc:"Model is its model as written in its file (empty: the backend's default)."`
	Schedule      string                `json:"schedule,omitempty" desc:"Schedule is its cron schedule; absent for one on events or run only by hand."`
	ScheduleText  string                `json:"scheduleText,omitempty" desc:"ScheduleText is the schedule in plain words (\"At 09:20, Monday through Friday\")."`
	Staleness     string                `json:"staleness,omitempty"`
	Timeout       string                `json:"timeout"`
	Rate          int                   `json:"rate,omitempty" desc:"Rate is how many runs one on events may start in any hour."`
	EachRun       string                `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun is how its runs relate: supersedes-previous (a run that works\nmakes earlier failures irrelevant) or stands-alone (each run's result\nis its own: one that didn't succeed is a gap); absent from an older core."`
	CatchUpWindow string                `json:"catchUpWindow,omitempty" desc:"CatchUpWindow is how far back an occurrence can be a gap (stands-alone only)."`
	GapList       []runstatus.Gap       `json:"gapList,omitempty" desc:"GapList are its gaps, oldest first (each-run stands-alone, show): each\noccurrence, why it's a gap, and its run."`
	Effort        string                `json:"effort" desc:"Effort is its effort setting (\"default\" leaves it to the\nbackend); empty for a program."`
	Folder        string                `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder; a\nprogram's data folder); frontends can filter by it."`
	Session       string                `json:"session" desc:"Session is \"save\" when runs keep their agent CLI session, else\n\"discard\"; empty for a program."`
	AgentModel    string                `json:"agentModel,omitempty" desc:"AgentModel and AgentEffort are the model and effort as the configured\nbackend's agent CLI takes them (claude --model/--effort; codex --model and\nmodel_reasoning_effort), worked out by the core so frontends never\ntranslate; empty means the CLI's default."`
	AgentEffort   string                `json:"agentEffort,omitempty"`
	Trusted       bool                  `json:"trusted" desc:"Trusted is whether it may run for real: what it can reach is what I\ntrusted, and so is each app or stream it depends on; Untrusted says\nwhy not."`
	Untrusted     string                `json:"untrusted,omitempty"`
	Changes       []string              `json:"changes,omitempty" desc:"Changes since it was last trusted, in a trust review."`
	Resumed       bool                  `json:"resumed,omitempty" desc:"Resumed is true when trusting with --resume turned it on."`
	Actions       Actions               "json:\"actions,omitempty\" desc:\"Actions are what can be done to it now, each with its command: turn-on\\nwhile turning it on has something to do (it, or what it depends on,\\nisn't trusted, or it's off: a routine paused with a schedule), its\\nreview first; pause or resume; run and dry-run (`run --detach`) on a\\nschedule, fire and fire-dry-run (`run`, given --event-json) on events;\\nsign-in for a program's secrets;\\ncatch-up and dismiss for gaps. A remote's are those its core takes\\nfrom here.\""
	Program       *ProgramView          `json:"program,omitempty" desc:"Program is a program's own: what runs and with what (by checksum)."`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty" desc:"CheckedTools are its allowlisted tools with the server offering each and\nwhether it's read-only, in a trust review (absent when its servers\ncouldn't be reached)."`
	ToolsError    string                `json:"toolsError,omitempty" desc:"ToolsError says why its tools couldn't be checked (e.g. a server needs\na sign-in)."`
	Dependencies  []DependencyRow       `json:"dependencies" desc:"Dependencies are everything it depends on, its own and those of what it\ndepends on (its plugins, its stream), each once, as its graph is walked:\nthe stream it listens to, its plugins, apps, permissions and sign-ins."`
	Warnings      []string              `json:"warnings,omitempty" desc:"Warnings are what to weigh before trusting it (a prompt on events\nwith write tools acts on outside event data), and what couldn't be worked out."`
}

func (x *Routine) View(a *App, status *runstatus.Status, now time.Time) RoutineView {
	return x.view(a, a.Assess(x), status, now)
}

func (x *Routine) view(a *App, rd Readiness, status *runstatus.Status, now time.Time) RoutineView {
	st := x.trigger.standing(a, x, rd, now)
	v := RoutineView{Routine: st.entry.After(status.Entry(x.Name()), true, true, now), Called: x.action.called(), Path: x.Path(),
		Description: x.Description(), Tools: []string{}, BuiltinTools: []string{}, Dependencies: a.dependencyRows(rd.all, rd.untrusted)}
	v.Untrusted = rd.untrustedText()
	v.Trusted = rd.trusted()
	c := rd.Config
	v.Timeout, v.Folder = settings.DurationText(c.Timeout), c.WorkFolder
	v.EachRun = settings.EachRunSupersedes
	v.EachRunText = "Replaces the last"
	if c.StandsAlone {
		v.EachRun, v.CatchUpWindow = settings.EachRunStandsAlone, settings.DurationText(c.CatchUpWindow)
		v.EachRunText = "Stands on its own (gaps within " + v.CatchUpWindow + ")"
	}
	x.action.describe(a, &v)
	x.trigger.describe(a, &v, rd, now)
	if v.Staleness != "" {
		v.StalenessText = "Runs up to " + v.Staleness + " late"
	}
	if v.Rate > 0 {
		v.RateText = fmt.Sprintf("At most %d runs an hour", v.Rate)
	}
	v.WontRun = wontRun(v.Dependencies)
	v.Actions = x.actions(v, a.needsTurnOn(x, rd))
	return v
}

func (x *Routine) CheckedView(ctx context.Context, a *App, status *runstatus.Status, now time.Time) RoutineView {
	rd := a.Assess(x)
	rd.Check(ctx, a, x)
	v := x.view(a, rd, status, now)
	v.CheckedTools, v.Warnings = rd.Tools, rd.Warnings
	return v
}

func (x *Routine) entry(rd Readiness) runstatus.Routine {
	e := runstatus.Routine{Name: x.Name(), Enabled: rd.broken || rd.Config.Enabled, TurnOn: rd.onlyTrust()}
	for _, p := range rd.Problems {
		e.Problems = append(e.Problems, x.problemOf(p))
	}
	for _, p := range rd.self {
		e.Problems = append(e.Problems, runstatus.Problem{Text: p.Text(), Fix: p.Fix, Untrusted: true})
	}
	return e
}

func (x *Routine) problemOf(p problem.Problem) runstatus.Problem {
	if t := x.trigger.approval(); t != nil && slices.Equal(p.By, []problem.Named{Stream{t.Stream}}) {
		return runstatus.Problem{Text: t.Stream + " " + p.What, Fix: p.Fix, Stream: t.Stream}
	}
	return runstatus.Problem{Text: p.Text(), Fix: p.Fix}
}

func (x *Routine) actions(v RoutineView, turnOn bool) Actions {
	name, tree := v.Name, Routines.Name()
	var as Actions
	x.trigger.actions(&as, name)
	if v.Running || v.CatchingUp != nil || v.LastRun != nil && v.LastRun.Outcome == runstatus.OutcomeQueued {
		as.add("stop", "stop", name)
	}
	as.toggle(tree, name, turnOn, v.Enabled, v.Trusted, "--resume")
	as.add("logs", tree, "logs", name)
	as.add("report", tree, "report", name)
	if x.action.memories() {
		as.add("memories", "memory", "list", "--routine", name)
	}
	if v.Program != nil && len(v.Program.Secrets) > 0 {
		as.add("sign-in", "auth", "login", name)
	}
	if v.Gaps > 0 {
		if v.CatchingUp == nil {
			as.add("catch-up", tree, "catch-up", name)
		}
		as.add("dismiss", tree, "dismiss", name)
	}
	as.add("edit", tree, "update", name)
	as.deletes(tree, name, "Its folder, settings, trust, secrets and memories are deleted; its run history and data folder are kept.")
	return as
}

func (x *Routine) turnOn(a *App) (TurnOn, error) {
	rd := a.Assess(x)
	if rd.broken {
		return TurnOn{}, rd.Err()
	}
	return x.trigger.turnOn(a, x, rd), nil
}

func (a *App) needsTurnOn(x *Routine, rd Readiness) bool {
	return !rd.broken && (!rd.trusted() || x.trigger.turnOn(a, x, rd).Resumes)
}

type runContext struct {
	occ          occurrence.Actual
	started      time.Time
	dryRun       bool
	log          io.Writer
	cfg          RunConfig
	events       []occurrence.Observed
	x            *Routine
	id           string
	note         func(func(*runstatus.Run))
	trustCommand string
	inherit      []*os.File
}

type RunResult struct {
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

func (a *App) Runnables() ([]*Routine, []Broken, error) {
	installations, broken, err := a.installed(Routines)
	out := make([]*Routine, 0, len(installations))
	for _, x := range installations {
		out = append(out, x.(*Routine))
	}
	return out, broken, err
}

func (a *App) Runnable(name string) (*Routine, error) {
	x, err := a.find(Routines, name)
	if err != nil {
		return nil, err
	}
	return x.(*Routine), nil
}

func (a *App) labeledOn(t *trust.Trigger) *routines.On {
	if t == nil {
		return nil
	}
	on := a.LabeledOn(routines.On{Stream: t.Stream, Type: t.Type})
	return &on
}

func (a *App) LabeledOn(on routines.On) routines.On {
	on.Label = ""
	if on.Type == "" {
		return on
	}
	if found, err := a.FindStream(on.Stream); err == nil {
		on.Label, _ = found.Label(on.Type)
	}
	return on
}

func (a *App) CheckOn(on routines.On) error {
	found, err := a.FindStream(on.Stream)
	if err != nil || on.Type == "" || found.Declares(on.Type) {
		return nil
	}
	return fmt.Errorf("on.type %s isn't one of the events the stream %s prints: it declares %s", on.Type, on.Stream, declaredText(found))
}

func (a *App) AddRoutine(ctx context.Context, name, from string, replace bool) (r routines.Routine, warning string, err error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		return r, "", err
	}
	return a.writeRoutine(ctx, name, from, raw, replace)
}

var ErrFromAFile = errors.New("a program, or a routine on events, is added from its file's path, in a terminal (`" + product.Command + " routines add <name> --from <path>`)")

func (a *App) CreateRoutine(ctx context.Context, name, file, source string, replace bool) (r routines.Routine, warning string, err error) {
	if replace {
		if x, err := a.Runnable(name); err == nil && (x.Prompt() == nil || x.On() != nil) {
			return r, "", fmt.Errorf("%s is %s: it's changed from its file's path, in a terminal (`%s routines update %s --from <path>`)",
				name, x.trigger.called(x.action.called()), product.Command, name)
		}
	}
	parsed, err := routines.Parse(name, file, source)
	if err != nil {
		return r, "", err
	}
	if parsed.On != nil || parsed.Prompt == nil {
		return r, "", ErrFromAFile
	}
	return a.writeRoutine(ctx, name, routines.PromptFile, []byte(source), replace)
}

func (a *App) writeRoutine(ctx context.Context, name, from string, raw []byte, replace bool) (r routines.Routine, warning string, err error) {
	parsed, err := routines.Parse(name, from, string(raw))
	if err != nil {
		return r, "", err
	}
	if p := parsed.Prompt; p != nil {
		if p := a.NoModel(); p != nil {
			return r, "", p.Err()
		}
		if warning, err = a.checkTools(ctx, &llmRoutine{p: *p}); err != nil {
			return r, warning, err
		}
	}
	if parsed.On != nil {
		if err := a.CheckOn(*parsed.On); err != nil {
			return r, warning, err
		}
	}
	if p := parsed.Program; p != nil {
		if err := a.secretNameFree(Routines, name, p.Secrets); err != nil {
			return r, warning, err
		}
	}
	r, err = add(a, Routines, name, parsed.Settings(Routines.Key(name, "")), replace, func() (routines.Routine, error) {
		return routines.In(a.Layout.Routines()).Write(name, from, raw, replace)
	})
	return r, warning, err
}

func declaredText(s streams.Stream) string {
	parts := make([]string, len(s.Events))
	for i, e := range s.Events {
		parts[i] = e.Type + " (" + e.Label + ")"
	}
	return strings.Join(parts, ", ")
}

func (x *Routine) On() *routines.On {
	t := x.trigger.approval()
	if t == nil {
		return nil
	}
	return &routines.On{Stream: t.Stream, Type: t.Type}
}
