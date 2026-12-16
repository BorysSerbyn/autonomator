package views

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type HookView struct {
	runstatus.Entry
	Remote        string                `json:"remote,omitempty"`
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Called        string                `json:"called" desc:"Called is what its action is, in a word: prompt or program (for showing;\nwhat it can do is its actions)."`
	Path          string                `json:"path" desc:"Path is its file in the app's folder: its prompt, or a program's\ndescription file."`
	Description   string                `json:"description,omitempty" desc:"Description is what its file says it does."`
	Source        string                `json:"source,omitempty" desc:"Source is its file as written (show)."`
	On            *hooks.On             `json:"on,omitempty" desc:"On is what it acts on when it runs on events: a stream's events, of one\ntype (or every type), with the type's label as its stream declares it.\nAbsent for one on a schedule (or by hand)."`
	ProblemsTitle string                `json:"problemsTitle" desc:"ProblemsTitle heads its problems (\"Can't schedule\" on a schedule,\n\"Can't run\" on events)."`
	ListText      string                `json:"listText" desc:"ListText is what its row in a list says under its name: its schedule\n(\"No schedule\" without one), or its events."`
	BatchText     string                `json:"batchText,omitempty" desc:"BatchText says, for a prompt on events, how its runs take events (\"One\nrun per event.\")."`
	About         string                `json:"about" desc:"About says, in its turn-on review, what it is and when it runs (\"Posts\nmy standup. Runs: At 09:20, Monday through Friday.\")."`
	AccessTitle   string                `json:"accessTitle" desc:"AccessTitle heads what trusting it approves (\"What it can reach\" for a\nprompt, \"What it runs\" for a program)."`
	NextRunText   string                `json:"nextRunText,omitempty" desc:"NextRunText says its next run (\"None\" without one), on a schedule."`
	FileTitle     string                `json:"fileTitle" desc:"FileTitle heads its file's card (\"Prompt file\", \"Program file\")."`
	Tag           string                `json:"tag,omitempty" desc:"Tag is the word shown beside its name in a list, when one is (\"Prompt\",\n\"Program\")."`
	Facts         []Fact                `json:"facts,omitempty" desc:"Facts are what its list row and its window say about when it runs, in\norder: its schedule and next run, or what it acts on and its stream's\nlast event."`
	TriggerTitle  string                `json:"triggerTitle,omitempty" desc:"TriggerTitle heads the card about what sets it off, when its window\nshows one (\"When it runs\", on events)."`
	MemoriesText  string                `json:"memoriesText,omitempty" desc:"MemoriesText says what its memories are, for a prompt."`
	ModelText     string                `json:"modelText,omitempty" desc:"ModelText is its Model row, for a prompt on a schedule: its model, or\n\"The backend's default\" (ModelDefault true) without one."`
	ModelDefault  bool                  `json:"modelDefault,omitempty"`
	SampleEvent   string                `json:"sampleEvent,omitempty" desc:"SampleEvent is the event JSON to fill in, on events, to fire it with\nby hand."`
	ReadOnlyNote  string                `json:"readOnlyNote" desc:"ReadOnlyNote says, under its file, that it's the app's copy and how to\nupdate it from a terminal."`
	FireNote      string                `json:"fireNote,omitempty" desc:"FireNote says, on events, what a dry run with a sample event needs."`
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
	Actions       Actions               "json:\"actions,omitempty\" desc:\"Actions are what can be done to it now, each with its command: turn-on\\nwhile turning it on has something to do (it, or what it depends on,\\nisn't trusted, or it's off: paused with a schedule), its\\nreview first; pause or resume; run and dry-run (`run --detach`) on a\\nschedule, fire and fire-dry-run (`run`, given --event-json) on events;\\nsign-in for a program's secrets;\\ncatch-up and dismiss for gaps. A remote's are those its core takes\\nfrom here.\""
	Program       *ProgramView          `json:"program,omitempty" desc:"Program is a program's own: what runs and with what (by checksum)."`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty" desc:"CheckedTools are its allowlisted tools with the server offering each and\nwhether it's read-only, in a trust review (absent when its servers\ncouldn't be reached)."`
	ToolsError    string                `json:"toolsError,omitempty" desc:"ToolsError says why its tools couldn't be checked (e.g. a server needs\na sign-in)."`
	Dependencies  []DependencyRow       `json:"dependencies" desc:"Dependencies are everything it depends on, its own and those of what it\ndepends on (its plugins, its stream), each once, as its graph is walked:\nthe stream it listens to, its plugins, apps, permissions and sign-ins."`
	Warnings      []string              `json:"warnings,omitempty" desc:"Warnings are what to weigh before trusting it (a prompt on events\nwith write tools acts on outside event data), and what couldn't be worked out."`
}

type Fact struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type DependencyRow struct {
	Name           string          `json:"name"`
	Called         string          `json:"called" desc:"Called is what it is, in a word (app, permission, sign-in, stream,\nplugin), for saying it: its view is the one field of the row set."`
	Off            bool            `json:"off,omitempty" desc:"Off is true for an app held closed while it runs, rather than needed\nrunning."`
	By             []string        `json:"by" desc:"By is what declares it, each named as a sentence would name it (\"its\nplugin imcp\", \"its stream mail-watch\", or \"it\" for its own)."`
	TrustedToo     bool            `json:"trustedToo,omitempty" desc:"TrustedToo is true while it isn't trusted and trusting what depends on it\ntrusts it too (a trust review then shows an app's scripts by checksum)."`
	Title          string          `json:"title" desc:"Title names it as what it is to what depends on it (\"Its stream, cal\"),\nto head its details."`
	TrustedTooText string          `json:"trustedTooText,omitempty" desc:"TrustedTooText says, while TrustedToo, what trusting it with what\ndepends on it means (\"Its stream, cal, is trusted with it: …\")."`
	App            *AppView        `json:"app,omitempty"`
	Permission     *PermissionView `json:"permission,omitempty"`
	SignIn         *SignInView     `json:"signIn,omitempty"`
	Stream         *StreamView     `json:"stream,omitempty" desc:"Stream, and Plugin, leave out their own dependencies: they're rows of\nthe same list, by them."`
	Plugin         *PluginView     `json:"plugin,omitempty"`
}

type AppView struct {
	Name          string             `json:"name"`
	Path          string             `json:"path,omitempty" desc:"Path is its app.yaml in the app's folders (absent while it isn't installed)."`
	Description   string             `json:"description,omitempty"`
	Source        string             `json:"source,omitempty" desc:"Source is its app.yaml as written (apps show)."`
	RunningScript *ExternalAppScript `json:"runningScript,omitempty" desc:"RunningScript, Start and Stop are the app's copies of the scripts that say whether it's running, open it and quit it; they run only once it's trusted."`
	Start         *ExternalAppScript `json:"start,omitempty"`
	Stop          *ExternalAppScript `json:"stop,omitempty"`
	Running       bool               `json:"running" desc:"Running is what its running script says; false while it isn't trusted, as its scripts run only once it is, and while RunningError says it gave no answer."`
	RunningText   string             `json:"runningText" desc:"RunningText says whether it's running, in words (\"Running\", \"Not running\",\n\"Unknown until trusted\", \"Unknown: <why>\")."`
	RunningError  string             `json:"runningError,omitempty" desc:"RunningError is why its running script gave no answer: it didn't finish in time, couldn't start, or exited with neither 0 (running) nor 1 (not running)."`
	Trusted       bool               `json:"trusted"`
	Untrusted     string             `json:"untrusted,omitempty"`
	Changes       []string           `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Problem       string             `json:"problem,omitempty" desc:"Problem is what keeps it from being opened: not installed, not loading, not trusted."`
	Fix           string             `json:"fix,omitempty" desc:"Fix is the command that fixes Problem, when there is one."`
	Dependents    []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that needs it running, or holds\nit closed (off); it can't be deleted while one does."`
	HeldBy        []string           `json:"heldBy,omitempty" desc:"HeldBy are the runs holding it closed now, by name: it isn't opened until they're done."`
	ReopenFailed  string             `json:"reopenFailed,omitempty" desc:"ReopenFailed says it was running before its holds and couldn't be opened again after them, and why; the scheduler tries again every 5 minutes until it runs."`
	ReopenFix     string             `json:"reopenFix,omitempty" desc:"ReopenFix is the command that fixes ReopenFailed."`
}

type PermissionView struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label" desc:"Label is what the OS calls it (Input Monitoring)."`
	State       permissions.Status `json:"state" jsonschema:"enum=granted,enum=missing,enum=unknown,enum=unsupported,enum=not-checked" desc:"State is what the scheduler last found: granted, missing, unknown (it\ncan't be checked), unsupported (not on this OS) or not-checked\n(nothing recorded yet). Only missing and not-checked keep it from\nrunning."`
	Where       string             `json:"where,omitempty" desc:"Where says where it's turned on, following \"turn it on\" (\"in System\nSettings > Privacy & Security > Input Monitoring\"), and SettingsURL is\nthe address that opens it (absent where there's none)."`
	SettingsURL string             `json:"settingsUrl,omitempty"`
	Fix         string             `json:"fix,omitempty" desc:"Fix says how to grant it: the command that asks the OS, or where it's\nturned on where it can't be asked for."`
	Blocks      bool               `json:"blocks" desc:"Blocks is true while its state keeps what needs it from running."`
	Shown       bool               `json:"shown" desc:"Shown is false where there's nothing to show about it (it can't be\nchecked, or isn't on this OS): frontends leave it out."`
	StateText   string             `json:"stateText" desc:"StateText is its state in words (\"Allowed\", \"Not allowed\", \"Not\nchecked yet\", \"Can't be checked\", \"Not on this computer\")."`
	Dependents  []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that needs it."`
}

type SignInView struct {
	Name       string         `json:"name"`
	Kind       string         `json:"kind,omitempty" jsonschema:"enum=remote,enum=local,enum=in-process,enum=api-key,enum=token,enum=program,enum=hook,enum=stream" desc:"Kind is what it signs in: a remote or local server, an in-process plugin, a\nmodel API's key or a token, or a program's, hook's or stream's own secrets."`
	SignedIn   bool           `json:"signedIn" desc:"SignedIn is false while it still needs signing in."`
	Problem    string         `json:"problem,omitempty" desc:"Problem says why it can't be told: a secret that can't be read (a\nlocked Keychain or keyring), which isn't the same as not signed in."`
	AccountOf  string         `json:"accountOf,omitempty" desc:"AccountOf is, for an account, the plugin it's an account of."`
	Fix        string         `json:"fix" desc:"Fix is the command that signs in."`
	Actions    Actions        `json:"actions,omitempty" desc:"Actions has sign-in while it still needs signing in."`
	Dependents []DependentRow `json:"dependents,omitempty" desc:"Dependents are what runs that needs it."`
}

type StreamView struct {
	Name         string                `json:"name"`
	FileTitle    string                `json:"fileTitle" desc:"FileTitle heads its file's card (\"Stream file\")."`
	Remote       string                `json:"remote,omitempty"`
	RemoteState  runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Path         string                `json:"path,omitempty"`
	Description  string                `json:"description,omitempty"`
	Source       string                `json:"source,omitempty" desc:"Source is its file as written (streams show)."`
	Mode         string                `json:"mode,omitempty" jsonschema:"enum=poll,enum=live" desc:"Mode is poll (run every interval: a discrete stream) or live (one\nlong-lived process that prints events as they happen)."`
	Interval     string                `json:"interval,omitempty" desc:"Interval and Timeout are a poll stream's: how often it runs, and how\nlong one poll may take."`
	Timeout      string                `json:"timeout,omitempty"`
	Program      *ProgramView          `json:"program,omitempty" desc:"Program is what runs and with what, which trusting it approves."`
	Enabled      bool                  `json:"enabled" desc:"Enabled is false while it's paused."`
	Trusted      bool                  `json:"trusted"`
	Untrusted    string                `json:"untrusted,omitempty" desc:"Untrusted says why it isn't trusted (not trusted yet, changed)."`
	Problem      string                `json:"problem,omitempty" desc:"Problem is what keeps it from running at all: not installed, not loading,\nits trust not readable; Fix the command that fixes it, when there is one."`
	Fix          string                `json:"fix,omitempty"`
	Changes      []string              `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Dependents   []DependentRow        `json:"dependents,omitempty" desc:"Dependents are what listens to it; it runs while one of\nthem is on (and it's trusted and not paused)."`
	LastPollAt   *time.Time            `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event."`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	LastEventAt  *time.Time            `json:"lastEventAt,omitempty"`
	Error        string                `json:"error,omitempty" desc:"Error is why its last poll failed or a live stream last ended early\n(cleared once it works again, or a permission it needs changes), and\nErrorAt when."`
	ErrorAt      *time.Time            `json:"errorAt,omitempty"`
	Dependencies []DependencyRow       `json:"dependencies,omitempty" desc:"Dependencies are what it depends on: the permissions the OS must allow\nit, the apps it needs running, and its sign-in."`
	Held         string                `json:"held,omitempty" desc:"Held says an app it needs is held closed, and by what: it's stopped\nuntil they're done, and that isn't an error (Error is absent meanwhile)."`
	Actions      Actions               `json:"actions,omitempty" desc:"Actions are what can be done to it now, each with its command (review,\nturn-on while it isn't trusted, pause or resume, sign-in, delete)."`
	Events       []StreamEvent         `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and what acts on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	ListText     string                `json:"listText" desc:"ListText is what its row in a list says under its name (\"Heard by\nopen-meet\", or that nothing listens)."`
	HooksTitle   string                `json:"hooksTitle" desc:"HooksTitle heads its listeners; HooksText says how\nmany, or that none listens and so it doesn't run."`
	HooksText    string                `json:"hooksText"`
	ReadOnlyNote string                `json:"readOnlyNote" desc:"ReadOnlyNote says, under its file, that it's the app's copy and how to\nupdate it from a terminal."`
	TrustNote    string                `json:"trustNote" desc:"TrustNote says what trusting it trusts, beside turning on what listens."`
	Hint         string                `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events), as a sentence: never a problem."`
	ModeText     string                `json:"modeText,omitempty" desc:"ModeText says how it runs, in words (\"Polls every 5m\", \"Runs live\")."`
	State        string                `json:"state,omitempty" jsonschema:"enum=ok,enum=paused,enum=untrusted,enum=held,enum=failing,enum=broken" desc:"State is where it stands: ok, paused, untrusted, held (an app it\nneeds is held closed), failing (its last poll or run failed) or broken\n(not installed, doesn't load); Summary says it in words and Health\nis its verdict (error, attention, none or ok)."`
	Summary      string                `json:"summary,omitempty"`
	Health       runstatus.Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	WontRun      string                `json:"wontRun,omitempty" desc:"WontRun says, while a permission it needs isn't allowed, that it won't\nrun until it is."`
}

type StreamEvent struct {
	HooksText string   `json:"hooksText" desc:"HooksText says what acts on it (\"Heard by a, b\"), or that nothing does."`
	Type      string   `json:"type"`
	Label     string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Hooks     []string `json:"hooks" desc:"Hooks are what acts on it: what listens for its type,\nand what listens for every type."`
}

type PluginView struct {
	Name         string          `json:"name"`
	Kind         string          `json:"kind,omitempty" jsonschema:"enum=in-process,enum=remote,enum=local" desc:"Kind and Endpoint are where it runs: in the app (in-process), at a URL\n(remote), or as a command (local); absent while no plugin has its name."`
	Endpoint     string          `json:"endpoint,omitempty"`
	Description  string          `json:"description,omitempty"`
	AccountOf    string          `json:"accountOf,omitempty" desc:"AccountOf is, for an account (a second sign-in of a plugin under a\nname of its own), the plugin it's an account of."`
	Dependencies []DependencyRow `json:"dependencies,omitempty" desc:"Dependencies are what it depends on whatever tools a prompt uses: the\npermissions the OS must allow it, the apps it needs running or held\nclosed, its sign-in and the plugins it uses. An app or permission only\nsome of its tools need is the prompt's own, listed by a prompt allowed\none of them."`
	Dependents   []DependentRow  `json:"dependents,omitempty" desc:"Dependents are what runs that depends on it."`
}

type Action struct {
	Name    string   `json:"name" jsonschema:"enum=run,enum=dry-run,enum=stop,enum=review,enum=turn-on,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete,enum=memories,enum=allow,enum=open,enum=trust,enum=install,enum=connect,enum=show"`
	Label   string   `json:"label" desc:"Label is what a button or menu item for it says."`
	Command []string "json:\"command\" desc:\"Command takes it: the CLI's arguments after its executable, to run as\\nthey are (with --json, but sign-in, which asks in a browser: --browser),\\nplus what the action asks for: fire's --event-json, dismiss's occurrence\\nor --all, edit's --from, report's --title and --description.\""
	Confirm *Confirm `json:"confirm,omitempty" desc:"Confirm, when set, is what to ask before taking it."`
	Review  bool     `json:"review,omitempty" desc:"Review is true when taking it trusts something not yet reviewed: show\nits review (the review action's output) first, and take it from there."`
	Help    string   `json:"help,omitempty" desc:"Help is its button's tooltip, when it has one."`
}

type Confirm struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type SetupStep struct {
	Step     string   `json:"step" jsonschema:"enum=templates,enum=backend,enum=routine,enum=sign-in,enum=turn-on,enum=usage,enum=mcp,enum=app,enum=permission,enum=data" desc:"Step is what it sets up (data: the data folder couldn't be\nconverted from an earlier version)."`
	Subject  string   `json:"subject,omitempty" desc:"Subject is the server or what runs that it's about (when it's about\none)."`
	Section  string   `json:"section,omitempty" jsonschema:"enum=routines,enum=hooks" desc:"Section is the section Subject is shown in, when it's something that\nruns."`
	Title    string   `json:"title" desc:"Title names the step (\"Model backend\", \"Sign in to tracker\")."`
	Done     bool     `json:"done"`
	Optional bool     `json:"optional,omitempty" desc:"Optional steps don't keep setup from being done: installing templates,\nand resuming a trusted prompt or program once another already runs on\nits schedule (a paused one may be paused on purpose)."`
	Auto     bool     `json:"auto,omitempty" desc:"Auto steps are done without asking: the interactive setup and\nfrontends run its commands as soon as they come to it (connecting\nClaude Code to the app's MCP server). Ask is empty."`
	Status   string   `json:"status" desc:"Status says where it stands, and Ask what to ask me before doing it, in\nwords for me."`
	Ask      string   `json:"ask,omitempty"`
	Prepare  string   "json:\"prepare,omitempty\" desc:\"Prepare is what to do outside the app before signing in (a sign-in\\nstep whose plugin needs it, e.g. creating a Slack app): numbered steps\\nto show, and have done, first. `auth login` shows them too.\""
	SignIn   string   "json:\"signIn,omitempty\" desc:\"SignIn is what the step still needs signed in (`auth login <signIn>`,\\nwith --browser on a desktop): a server, or the api backend's key.\""
	Setting  string   `json:"setting,omitempty" desc:"Setting is the setting the step chooses, for frontends to show and set\n(backend: llm.backend)."`
	Settings []string `json:"settings,omitempty" desc:"Settings are further settings the step needs set, for frontends to show\nand set with each setting's own control (backend: the api backend's\nURL and model)."`
	Commands []string `json:"commands,omitempty" desc:"Commands do the step once I've answered, as shell lines for an agent:\nplaceholders in <angle brackets> are my answers, and a trailing #\ncomment says when a command applies or what to do with its output."`
	Actions  Actions  `json:"actions,omitempty" desc:"Actions are the step's commands that need no answer of mine, as argv\n(each with its label): what a frontend or the interactive setup runs,\nin order, once I've said yes to Ask."`
	Group    string   `json:"group" desc:"Group is the title of the group it's shown in (\"Templates\", \"Model\nbackend\", \"What they need\", \"Turn on\"): SetupOutput.groups\nlists them in order, with their progress."`
}

type SetupOutput struct {
	Steps     []SetupStep  `json:"steps"`
	Groups    []SetupGroup `json:"groups" desc:"Groups are the groups steps are shown in, in order, each with its\nprogress in words; a step names its group."`
	Done      bool         `json:"done" desc:"Done is true when every step that isn't optional is; Remaining counts\nthose that aren't."`
	Remaining int          `json:"remaining"`
}

type SetupGroup struct {
	Title       string `json:"title"`
	Single      bool   `json:"single,omitempty" desc:"Single is true for a group shown as one prominent step (templates, the\nmodel backend, plan usage, Claude Code)."`
	Progress    string `json:"progress" desc:"Progress says how many of its steps are done (\"2 of 3 done\")."`
	steps, done int
}

type Section struct {
	Name       string          `json:"name" jsonschema:"enum=automations,enum=streams,enum=notifications" desc:"Name is the section's, as views' section says it."`
	Noun       string          `json:"noun" desc:"Noun is what one of its things is called (\"routine\", \"hook\",\n\"stream\"), for sentences such as a bug report's."`
	Title      string          `json:"title"`
	Subtitle   string          `json:"subtitle,omitempty"`
	EmptyTitle string          `json:"emptyTitle,omitempty" desc:"EmptyTitle heads Empty, when it has a title."`
	Empty      string          `json:"empty" desc:"Empty is what its list says with nothing in it."`
	ErrorTitle string          `json:"errorTitle" desc:"ErrorTitle heads why its list couldn't be read."`
	Footer     string          `json:"footer,omitempty" desc:"Footer is what its list says under it."`
	TurnOnHelp string          `json:"turnOnHelp,omitempty" desc:"TurnOnHelp and ReviewHelp are its list rows' turn-on tooltips: when\nthere's nothing new to trust, and when there is."`
	ReviewHelp string          `json:"reviewHelp,omitempty"`
	StaleTitle string          `json:"staleTitle" desc:"StaleTitle and StaleText say that the scheduler isn't updating its\nstatus, above its list."`
	StaleText  string          `json:"staleText"`
	Filters    []SectionFilter `json:"filters,omitempty" desc:"Filters are the ways its list can be narrowed, each with its own empty\nwords."`
}

type SectionFilter struct {
	Filter     string `json:"filter" jsonschema:"enum=waiting,enum=system,enum=run"`
	Waiting    bool   `json:"waiting,omitempty" desc:"Waiting and Source are the flags notifications list takes to list it\n(--waiting, --source)."`
	Source     string `json:"source,omitempty"`
	Title      string `json:"title"`
	EmptyTitle string `json:"emptyTitle"`
	Empty      string `json:"empty"`
}

type PermissionRequest struct {
	PermissionView
	Asked        bool   `json:"asked" desc:"Asked is whether the scheduler asked the OS (the first time, macOS\nshows its prompt naming the app; after that only its settings change\nit); Why says why not."`
	Why          string `json:"why,omitempty"`
	Instructions string `json:"instructions,omitempty" desc:"Instructions say what I do now, while it isn't granted: answer the\nOS's prompt, or switch it on where it's turned on."`
}

type PermissionReport struct {
	CheckedAt   *time.Time       `json:"checkedAt,omitempty" desc:"CheckedAt is when the scheduler last checked (absent: never, so every\nstate is not-checked)."`
	Permissions []PermissionView `json:"permissions"`
}

type ProgramView struct {
	Executable string              `json:"executable" desc:"Executable is the app's copy, the one that runs."`
	Checksum   string              `json:"checksum,omitempty" desc:"Checksum is the executable's SHA-256 (trust is keyed to it)."`
	Args       []string            `json:"args"`
	Writes     bool                `json:"writes" desc:"Writes is whether it can change anything: a dry run passes it\n--dry-run; one that doesn't write runs as it is. WritesText says it in\nwords."`
	WritesText string              `json:"writesText"`
	Secrets    []ProgramSecretView `json:"secrets"`
}

type ProgramSecretView struct {
	Name   string `json:"name"`
	Env    string `json:"env" desc:"Env is the environment variable it's passed as."`
	Stored bool   `json:"stored"`
}

type DependentRow struct {
	Name string `json:"name"`
	Off  bool   `json:"off,omitempty" desc:"Off is true when it holds this closed while it runs, rather than needing\nit running."`
}

type ExternalAppScript struct {
	Path     string `json:"path"`
	Checksum string `json:"checksum,omitempty" desc:"Checksum is its SHA-256 (trust is keyed to it)."`
}
