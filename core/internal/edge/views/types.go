package views

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type HookView struct {
	runstatus.Entry
	RemoteState   runstatus.RemoteState `json:"remoteState,omitempty" jsonschema:"enum=connected,enum=unreachable,enum=incompatible"`
	Called        string                `json:"called" desc:"Called is what its action is, in a word: prompt or program (for showing;\nwhat it can do is its actions)."`
	Path          string                `json:"path" desc:"Path is its file in the app's folder: its prompt, or a program's\ndescription file."`
	Description   string                `json:"description,omitempty" desc:"Description is what its file says it does."`
	Source        string                `json:"source,omitempty" desc:"Source is its file as written (show)."`
	On            *automations.On       `json:"on,omitempty" desc:"On is what it acts on when it runs on events: a stream's events, of one\ntype (or every type), with the type's label as its stream declares it.\nAbsent for one on a schedule (or by hand)."`
	Expect        *automations.Expect   `json:"expect,omitempty" desc:"Expect is when its events should come, when its file says: a window\nopens at each of its schedule's times and stays open for its grace; one\nthat closes with no event heard gives it a missed event."`
	PingURL       string                `json:"pingUrl,omitempty" desc:"PingURL is the address a job on its computer pings it at, for one on\nthe pings stream (show only; absent for a remote's, whose address is on\nthe remote's own loopback): ?fail at its end says the job failed."`
	ListText      string                `json:"listText" desc:"ListText is what its row in a list says under its name: its schedule\n(\"No schedule\" without one), or its events."`
	BatchText     string                `json:"batchText,omitempty" desc:"BatchText says, for a prompt on events, how its runs take events (\"One\nrun per event.\")."`
	About         string                `json:"about" desc:"About says, in its turn-on review, what it is and when it runs (\"Posts\nmy standup. Runs: At 09:20, Monday through Friday.\")."`
	AccessTitle   string                `json:"accessTitle" desc:"AccessTitle heads what trusting it approves (\"What it can reach\" for a\nprompt, \"What it runs\" for a program)."`
	NextRunText   string                `json:"nextRunText,omitempty" desc:"NextRunText says its next run (\"None\" without one), on a schedule."`
	FileTitle     string                `json:"fileTitle" desc:"FileTitle heads its file's card (\"Prompt file\", \"Program file\")."`
	Tag           string                `json:"tag,omitempty" desc:"Tag is the word shown beside its name in a list, when one is (\"Prompt\",\n\"Program\")."`
	Facts         []Fact                `json:"facts,omitempty" desc:"Facts are what its list row and its window say about when it runs, in\norder: its schedule and next run, or what it acts on and its stream's\nlast event, which a list leaves out."`
	TriggerTitle  string                `json:"triggerTitle,omitempty" desc:"TriggerTitle heads the card about what sets it off, when its window\nshows one (\"When it runs\", on events)."`
	MemoriesText  string                `json:"memoriesText,omitempty" desc:"MemoriesText says what its memories are, for a prompt."`
	ModelText     string                `json:"modelText,omitempty" desc:"ModelText is its Model row, for a prompt on a schedule: the model and the\nprovider it runs on now (\"opus · high, on Claude Code\"). ModelDefault is true when that's\nthe provider's default model."`
	ModelDefault  bool                  `json:"modelDefault,omitempty"`
	SampleEvent   string                `json:"sampleEvent,omitempty" desc:"SampleEvent is the event JSON to fill in, on events, to fire it with\nby hand."`
	ReadOnlyNote  string                `json:"readOnlyNote" desc:"ReadOnlyNote says, under its file, that it's the app's copy and how to\nupdate it from a terminal."`
	FireNote      string                `json:"fireNote,omitempty" desc:"FireNote says, on events, what a dry run with a sample event needs."`
	Extra         *ExtraView            `json:"extra,omitempty" desc:"Extra says, in words, what a run by hand can be given for that run\nalone (start's, run's and fire's --extra): a prompt's extra\ninstructions, a program's extra arguments. Absent from an older core."`
	When          string                `json:"when" desc:"When says what sets it off, in words: its schedule (\"At 09:20, Monday\nthrough Friday\"), \"By hand\", or its events (\"When End key pressed (from\nkeys)\")."`
	EachRunText   string                `json:"eachRunText,omitempty" desc:"EachRunText says EachRun in words."`
	RateText      string                `json:"rateText,omitempty" desc:"RateText says Rate in words."`
	StalenessText string                `json:"stalenessText,omitempty" desc:"StalenessText says Staleness in words."`
	WontRun       string                `json:"wontRun,omitempty" desc:"WontRun says, while something keeps it from running (its own file, folder\nor provider, or anything it needs: a permission, a sign-in, an app, a\nstream, an automation it relies on), that it won't run, and why."`
	Batch         bool                  `json:"batch,omitempty" desc:"Batch (a prompt's on events) gives one run every event that waited for it."`
	Tools         []string              `json:"tools"`
	BuiltinTools  []string              `json:"builtinTools" desc:"BuiltinTools are the agent CLI built-in tools its runs may use."`
	LLMProviders  *LLMProvidersView     `json:"llmProviders,omitempty" desc:"LLMProviders are the providers a prompt can run on, and the one it runs on; absent for a program."`
	Fixed         []Fact                `json:"fixed,omitempty" desc:"Fixed are the values it gives its plugins that the model can't change, a\nline each (\"cogsworth's project\", \"acme\" as JSON writes it), which\ntrusting it approves."`
	Schedule      string                `json:"schedule,omitempty" desc:"Schedule is its cron schedule; absent for one on events or run only by hand."`
	ScheduleText  string                `json:"scheduleText,omitempty" desc:"ScheduleText is the schedule in plain words (\"At 09:20, Monday through Friday\")."`
	Staleness     string                `json:"staleness,omitempty"`
	Timeout       string                `json:"timeout"`
	Rate          int                   `json:"rate,omitempty" desc:"Rate is how many runs one on events may start in any hour."`
	EachRun       string                `json:"eachRun,omitempty" jsonschema:"enum=supersedes-previous,enum=stands-alone" desc:"EachRun is how its runs relate: supersedes-previous (a run that works\nmakes earlier failures irrelevant) or stands-alone (each run's result\nis its own: one that didn't succeed is a gap); absent from an older core."`
	CatchUpWindow string                `json:"catchUpWindow,omitempty" desc:"CatchUpWindow is how far back an occurrence can be a gap (stands-alone only)."`
	GapList       []runstatus.Gap       `json:"gapList,omitempty" desc:"GapList are its gaps, oldest first (each-run stands-alone, show): each\noccurrence, why it's a gap, and its run."`
	Folder        string                `json:"folder,omitempty" desc:"Folder is where its runs work (absent: a temporary folder; a\nprogram's data folder); frontends can filter by it."`
	Session       string                `json:"session" desc:"Session is \"save\" when runs keep their session, else\n\"discard\"; empty for a program."`
	Trusted       bool                  `json:"trusted" desc:"Trusted is whether it may run for real: what it can reach is what I\ntrusted, and so is everything it depends on; its problems say\nwhy not."`
	Changes       []string              `json:"changes,omitempty" desc:"Changes since it was last trusted, in a trust review."`
	Resumed       bool                  `json:"resumed,omitempty" desc:"Resumed is true when trusting with --resume turned it on."`
	Actions       Actions               "json:\"actions,omitempty\" desc:\"Actions are what can be done to it now, each with its command: turn-on\\nwhile turning it on has something to do (it, or what it depends on,\\nisn't trusted, or it's off: paused with a schedule), its\\nreview first; pause or resume; run and dry-run (`run --detach`) on a\\nschedule, fire and fire-dry-run (`run`, given --event-json) on events;\\nsign-in for a program's secrets;\\ncatch-up and dismiss for gaps. A remote's are those its core takes\\nfrom here.\""
	Program       *ProgramView          `json:"program,omitempty" desc:"Program is a program's own: what runs and with what (by checksum)."`
	CheckedTools  []mcp.Tool            `json:"checkedTools,omitempty" desc:"CheckedTools are its allowlisted tools with the server offering each and\nwhether it's read-only, in a trust review (absent when its servers\ncouldn't be reached)."`
	ToolsError    string                `json:"toolsError,omitempty" desc:"ToolsError says why its tools couldn't be checked (e.g. a server needs\na sign-in)."`
	Dependencies  []DependencyRow       `json:"dependencies" desc:"Dependencies are everything it depends on, its own and those of what it\ndepends on (its plugins, its stream), each once, as its graph is walked:\nthe stream it listens to, its plugins, apps, permissions and sign-ins, and\nthe automations it relies on, each with its own."`
	Review        *ReviewView           `json:"review,omitempty" desc:"Review is what to weigh before saying yes, in a trust review (trust\n--check) only."`
	Warnings      []string              `json:"warnings,omitempty" desc:"Warnings are what to weigh before trusting it (a prompt on events\nwith write tools acts on outside event data), and what couldn't be worked out."`
}

type ExtraView struct {
	Label string `json:"label" desc:"Label is the menu item that opens the box to run it with them (\"Run with\nInstructions…\")."`
	Title string `json:"title" desc:"Title heads the box they're written in (\"Extra instructions\"; on\nevents, where Fire offers it beside the sample, \"(optional)\" too)."`
	Note  string `json:"note" desc:"Note says what's done with them."`
}

type Fact struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type DependencyRow struct {
	Name           string          `json:"name"`
	Called         string          `json:"called" desc:"Called is what it is, in a word (app, permission, sign-in, stream,\nplugin, automation, dataset), for saying it: its view is the one field of the row set."`
	Off            bool            `json:"off,omitempty" desc:"Off is true for an app held closed while it runs, rather than needed\nrunning."`
	By             []string        `json:"by" desc:"By is what declares it, each named as a sentence would name it (\"its\nplugin imcp\", \"its stream mail-watch\", or \"it\" for its own)."`
	TrustedToo     bool            `json:"trustedToo,omitempty" desc:"TrustedToo is true while it isn't trusted and trusting what depends on it\ntrusts it too (a trust review then shows an app's scripts by checksum)."`
	Title          string          `json:"title" desc:"Title names it as what it is to what depends on it (\"Its stream, cal\"), or\nby itself in a review (\"The stream cal\"), to head its details."`
	TrustedTooText string          `json:"trustedTooText,omitempty" desc:"TrustedTooText says, in a review's trusts, what uses it and what trusting it means."`
	App            *AppView        `json:"app,omitempty"`
	Permission     *PermissionView `json:"permission,omitempty"`
	SignIn         *SignInView     `json:"signIn,omitempty"`
	Stream         *StreamView     `json:"stream,omitempty" desc:"Stream, and Plugin, leave out their own dependencies: they're rows of\nthe same list, by them."`
	Plugin         *PluginView     `json:"plugin,omitempty"`
	Automation     *HookView       `json:"automation,omitempty" desc:"Automation is one it relies on, whole: what that one depends on is in its\nown dependencies, and not in this list."`
	Dataset        *DatasetView    `json:"dataset,omitempty"`
}

type ReviewView struct {
	TrustsTitle string             `json:"trustsTitle,omitempty" desc:"TrustsTitle heads Trusts."`
	Trusts      []DependencyRow    `json:"trusts,omitempty" desc:"Trusts are what the same yes trusts beside it, itself or through\nanother, each once however many use it. An automation's own dependencies\nare still in it, but those that are trusted too are rows of this list."`
	UnmetTitle  string             `json:"unmetTitle,omitempty" desc:"UnmetTitle heads Unmet."`
	Unmet       []runstatus.Reason `json:"unmet,omitempty" desc:"Unmet is what will still keep it from running once it's trusted and\nturned on, each with its fix: never what the yes itself settles."`
}

type AppView struct {
	Name          string             `json:"name"`
	Path          string             `json:"path,omitempty" desc:"Path is its app.yaml in the app's folders (absent while it isn't installed)."`
	Description   string             `json:"description,omitempty"`
	Source        string             `json:"source,omitempty" desc:"Source is its app.yaml as written (apps show)."`
	RunningScript *ExternalAppScript `json:"runningScript,omitempty" desc:"RunningScript, Start and Stop are the app's copies of the scripts that say whether it's running, open it and quit it; they run only once it's trusted."`
	Start         *ExternalAppScript `json:"start,omitempty"`
	Stop          *ExternalAppScript `json:"stop,omitempty"`
	Running       bool               `json:"running" desc:"Running is what its running script says; false while it isn't trusted, as its scripts run only once it is, and while it gives no answer (it doesn't finish in time, can't start, or exits with neither 0 nor 1)."`
	RunningText   string             `json:"runningText" desc:"RunningText says whether it's running, in words (\"Running\", \"Not running\",\n\"Unknown until trusted\", \"Unknown: <why>\")."`
	Trusted       bool               `json:"trusted"`
	Changes       []string           `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Problems      []runstatus.Reason `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs, as status\nlists them for it, each with its fix."`
	Dependents    []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that needs it running, or holds\nit closed (off); it can't be deleted while one does."`
	HeldBy        []string           `json:"heldBy,omitempty" desc:"HeldBy are the runs holding it closed now, by name: it isn't opened until they're done."`
}

type DatasetView struct {
	Name        string             `json:"name"`
	Path        string             `json:"path,omitempty" desc:"Path is its dataset.yaml in the app's folders (absent while it isn't installed)."`
	Description string             `json:"description,omitempty"`
	Source      string             `json:"source,omitempty" desc:"Source is its dataset.yaml as written (datasets show)."`
	Version     int                `json:"version,omitempty" desc:"Version is the version of the dataset its dataset.yaml describes."`
	Keeps       []Fact             `json:"keeps,omitempty" desc:"Keeps is each kind of file it keeps, by name: where files of that kind go, and how long they're kept."`
	Migrate     *ExternalAppScript `json:"migrate,omitempty" desc:"Migrate is its copy of the script that converts the files of an earlier version; it runs only once it's trusted."`
	Folder      string             `json:"folder,omitempty" desc:"Folder is where its files are, apart from its dataset.yaml: updating or removing the dataset leaves them there."`
	Trusted     bool               `json:"trusted" desc:"Trusted is whether its dataset.yaml is what I trusted; until it is, nothing in it can be read or written."`
	Changes     []string           `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Problems    []runstatus.Reason `json:"problems,omitempty" desc:"Problems are what's wrong with it, as status lists them for it, each with its fix."`
	Dependents  []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that relies on it, itself or through a plugin."`
}

type PermissionView struct {
	Permission  string             `json:"permission"`
	Label       string             `json:"label" desc:"Label is what the OS calls it (Input Monitoring)."`
	State       permissions.Status `json:"state" jsonschema:"enum=granted,enum=missing,enum=unknown,enum=unsupported,enum=not-checked" desc:"State is what the daemon last found: granted, missing, unknown (it\ncan't be checked), unsupported (not on this OS) or not-checked\n(nothing recorded yet). Only missing and not-checked keep it from\nrunning."`
	Where       string             `json:"where,omitempty" desc:"Where says where it's turned on, following \"turn it on\" (\"in System\nSettings > Privacy & Security > Input Monitoring\"), and SettingsURL is\nthe address that opens it (absent where there's none)."`
	SettingsURL string             `json:"settingsUrl,omitempty"`
	Fix         string             `json:"fix,omitempty" desc:"Fix says how to grant it: the command that asks the OS, or where it's\nturned on where it can't be asked for."`
	Blocks      bool               `json:"blocks" desc:"Blocks is true while its state keeps what needs it from running."`
	Shown       bool               `json:"shown" desc:"Shown is false where there's nothing to show about it (it can't be\nchecked, or isn't on this OS): frontends leave it out."`
	StateText   string             `json:"stateText" desc:"StateText is its state in words (\"Allowed\", \"Not allowed\", \"Not\nchecked yet\", \"Can't be checked\", \"Not on this computer\")."`
	Problems    []runstatus.Reason `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs, as status\nlists them for it, each with its fix."`
	Dependents  []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that needs it."`
}

type SignInView struct {
	Name       string             `json:"name"`
	Kind       string             `json:"kind,omitempty" jsonschema:"enum=remote,enum=local,enum=api-key,enum=token,enum=program,enum=hook,enum=stream" desc:"Kind is what it signs in: a remote or local server, a model API's key\nor a token, or a program's or stream's own secrets.\nhook is a program's on events, as a remote on an earlier version says it."`
	SignedIn   bool               `json:"signedIn" desc:"SignedIn is false while it still needs signing in."`
	Unreadable string             `json:"unreadable,omitempty" desc:"Unreadable says why whether it's signed in can't be told: a secret that\ncan't be read (a locked Keychain or keyring), which isn't the same as\nnot signed in, so SignedIn keeps what was last read."`
	AccountOf  string             `json:"accountOf,omitempty" desc:"AccountOf is, for an account, the plugin it's an account of."`
	Fix        string             `json:"fix" desc:"Fix is the command that signs in."`
	Problems   []runstatus.Reason `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs, as status\nlists them for it, each with its fix."`
	Actions    Actions            `json:"actions,omitempty" desc:"Actions has sign-in while it still needs signing in."`
	Dependents []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that needs it."`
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
	Changes      []string              `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Problems     []runstatus.Reason    `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs, as status\nlists them for it, each with its fix."`
	Dependents   []DependentRow        `json:"dependents,omitempty" desc:"Dependents are what listens to it; it runs while one of\nthem is on (and it's trusted and not paused)."`
	LastPollAt   *time.Time            `json:"lastPollAt,omitempty" desc:"LastPollAt is when a poll last worked; StartedAt when a live stream\nlast started; LastEventAt when it last printed a new event (a list leaves\nout both the last poll and the last event); FailedAt,\nwhile its failing is one of its problems, since when it's been failing."`
	StartedAt    *time.Time            `json:"startedAt,omitempty"`
	LastEventAt  *time.Time            `json:"lastEventAt,omitempty"`
	FailedAt     *time.Time            `json:"failedAt,omitempty"`
	Dependencies []DependencyRow       `json:"dependencies,omitempty" desc:"Dependencies are what it depends on: the permissions the OS must allow\nit, the apps it needs running, and its sign-in."`
	Held         string                `json:"held,omitempty" desc:"Held says an app it needs is held closed, and by what: it's stopped\nuntil they're done, and that isn't an error (its failing isn't a problem\nmeanwhile)."`
	Actions      Actions               `json:"actions,omitempty" desc:"Actions are what can be done to it now, each with its command (review,\nturn-on while it isn't trusted, pause or resume, sign-in, delete)."`
	Events       []StreamEvent         `json:"events,omitempty" desc:"Events are the events it declares it prints, in its file's order,\neach with its label and what acts on it. Absent when it\ndeclares none: it may print any type (Hint says so)."`
	ListText     string                `json:"listText" desc:"ListText is what its row in a list says under its name (\"Heard by\nopen-meet\", or that nothing listens)."`
	HooksTitle   string                `json:"hooksTitle" desc:"HooksTitle heads its listeners; HooksText says how\nmany, or that none listens and so it doesn't run."`
	HooksText    string                `json:"hooksText"`
	ReadOnlyNote string                `json:"readOnlyNote" desc:"ReadOnlyNote says, under its file, that it's the app's copy and how to\nupdate it from a terminal."`
	TrustNote    string                `json:"trustNote" desc:"TrustNote says what trusting it trusts, beside turning on what listens."`
	Hint         string                `json:"hint,omitempty" desc:"Hint is a nudge about how it's written that doesn't keep it from\nrunning (it doesn't declare its events), as a sentence: never a problem."`
	ModeText     string                `json:"modeText,omitempty" desc:"ModeText says how it runs, in words (\"Polls every 5m\", \"Runs live\")."`
	Summary      string                `json:"summary,omitempty" desc:"Summary is where it stands in a few words (\"Stopped: …\" while an app\nit needs is held closed, its worst problem, or ModeText),\nand Health its status: the worst of its problems (a pause is one), none\nwhile it's stopped."`
	Health       runstatus.Health      `json:"health,omitempty" jsonschema:"enum=ok,enum=error,enum=attention,enum=none"`
	Review       *ReviewView           `json:"review,omitempty" desc:"Review is what to weigh before saying yes, in a trust review (trust\n--check) only."`
	WontRun      string                `json:"wontRun,omitempty" desc:"WontRun says, while something it needs keeps it from running (a\npermission, a sign-in, an app, a stream), that it won't run, and why."`
}

type StreamEvent struct {
	HooksText string   `json:"hooksText" desc:"HooksText says what acts on it (\"Heard by a, b\"), or that nothing does."`
	Type      string   `json:"type"`
	Label     string   `json:"label" desc:"Label is what it means, in words (\"End key pressed\")."`
	Hooks     []string `json:"hooks" desc:"Hooks are what acts on it: what listens for its type,\nand what listens for every type."`
}

type PluginView struct {
	Name         string             `json:"name"`
	Kind         string             `json:"kind,omitempty" jsonschema:"enum=remote,enum=local" desc:"Kind and Endpoint are where it runs: at a URL (remote), or as a command\n(local); absent while no plugin has its name."`
	Endpoint     string             `json:"endpoint,omitempty"`
	Description  string             `json:"description,omitempty"`
	AccountOf    string             `json:"accountOf,omitempty" desc:"AccountOf is, for an account (a second sign-in of a plugin under a\nname of its own), the plugin it's an account of."`
	Path         string             `json:"path,omitempty" desc:"Path is its plugin.yaml in the app's folders."`
	Trusted      bool               `json:"trusted" desc:"Trusted is whether it may run: its plugin.yaml, and the files in its\nfolder that it runs, are what I trusted. Nothing of it runs until then."`
	Changes      []string           `json:"changes,omitempty" desc:"Changes since it was last trusted."`
	Reach        []Fact             `json:"reach,omitempty" desc:"Reach is what trusting it lets it do, a line each: the command it runs\nor the address it's at, the files of its folder that run (by checksum)\nand the secrets it's given."`
	Problems     []runstatus.Reason `json:"problems,omitempty" desc:"Problems are what's wrong with it and with what it needs, as status\nlists them for it, each with its fix."`
	Tools        []mcp.Tool         `json:"tools,omitempty" desc:"Tools are those it offered when the daemon last listed them (every few\nminutes, while it's reachable and the apps it needs are running),\neach marked read-only or not."`
	Warnings     []string           `json:"warnings,omitempty" desc:"Warnings are what's odd about its tools without breaking them, as tools\nwith no annotations, which are treated as writes."`
	Dependencies []DependencyRow    `json:"dependencies,omitempty" desc:"Dependencies are what it depends on whatever tools a prompt uses: the\npermissions the OS must allow it, the apps it needs running or held\nclosed, its sign-in and the plugins it uses. An app or permission only\nsome of its tools need is the prompt's own, listed by a prompt allowed\none of them."`
	Dependents   []DependentRow     `json:"dependents,omitempty" desc:"Dependents are what runs that depends on it."`
}

type PluginCheck struct {
	PluginView
	OK          bool   `json:"ok"`
	Problem     string `json:"problem,omitempty" desc:"Problem is why prompts couldn't use it (doesn't start, not signed in, bad tools)."`
	NeedsSignIn bool   "json:\"needsSignIn,omitempty\" desc:\"NeedsSignIn means its server asked for a sign-in, so its tools weren't\\nlisted (`auth login <name>`).\""
}

type Action struct {
	Name    string   `json:"name" jsonschema:"enum=run,enum=dry-run,enum=stop,enum=review,enum=turn-on,enum=turn-on-all,enum=pause,enum=resume,enum=logs,enum=report,enum=fire,enum=fire-dry-run,enum=sign-in,enum=catch-up,enum=dismiss,enum=edit,enum=delete,enum=memories,enum=allow,enum=open,enum=trust,enum=install,enum=uninstall,enum=connect,enum=enable,enum=disable,enum=check,enum=remove,enum=sign-out,enum=show,enum=set,enum=add,enum=move-up,enum=move-down"`
	Label   string   `json:"label" desc:"Label is what a button or menu item for it says."`
	Command []string "json:\"command\" desc:\"Command takes it: the CLI's arguments after its executable, to run as\\nthey are (with --json, but sign-in, which asks in a browser: --browser),\\nplus what the action asks for: fire's --event-json, dismiss's occurrence\\nor --all, edit's --from, report's --title and --description.\""
	Confirm *Confirm `json:"confirm,omitempty" desc:"Confirm, when set, is what to ask before taking it."`
	Review  bool     `json:"review,omitempty" desc:"Review is true when taking it trusts something not yet reviewed, or\nleaves something it needs paused: show its review (the review action's output) first, and take it from there."`
	Help    string   `json:"help,omitempty" desc:"Help is its button's tooltip, when it has one."`
	Setting string   "json:\"setting,omitempty\" desc:\"Setting, for set, is the setting it sets: show that setting's row, which\\nsets it with `settings set`, rather than a button.\""
}

type Confirm struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type SetupProblem struct {
	runstatus.Reason
	Actions []Action `json:"actions" desc:"Actions are the commands in Fix that a frontend can take: a button\neach, but one with Setting, which is that setting's row. One with\nReview trusts something: show its review first, on its Target."`
}

type SetupStep struct {
	SetupProblem
	Title  string  `json:"title" desc:"Title says it in a few words, and Detail explains it in a line, for a window: neither has a command in it."`
	Detail string  `json:"detail,omitempty"`
	Button *Action `json:"button,omitempty" desc:"Button is the one of Actions that takes it, as its row's button says it; absent when there's only a setting to show or something to do elsewhere. For add, let me choose among \"providers offers\" rather than run it."`
}

type SetupOutput struct {
	Problems []SetupStep      `json:"problems" desc:"Problems are the setup problems still open, in the status's order;\nsetup is done when there are none."`
	Badge    string           `json:"badge,omitempty" desc:"Badge says how many are left in a word or two (\"2 to do\"), for a frontend\nto show beside its setup; absent with none."`
	Open     runstatus.Target `json:"open" desc:"Open is what opening the app shows: setup while a setup problem is open\n(show-setup), else the page the app is built to open on: the automations\n(show-app) unless it chose another, which counts only while it's installed."`
}

type RemotesView struct {
	Remotes []runstatus.Remote `json:"remotes"`
	Count   string             `json:"count" desc:"Count says how many there are (\"7 remotes\", \"None\")."`
	Health  runstatus.Health   `json:"health,omitempty" jsonschema:"enum=error,enum=attention" desc:"Health is the worst of their problems'; absent when none has one."`
	Summary string             `json:"summary,omitempty" desc:"Summary says what's wrong among them in a line: the worst problem of the\nonly remote that has any, else how many have (\"2 have problems\"); absent\nwhen none has."`
}

type Section struct {
	Name       string          `json:"name" jsonschema:"enum=automations,enum=streams,enum=notifications,enum=providers" desc:"Name is the section's, as views' section says it."`
	Noun       string          `json:"noun" desc:"Noun is what one of its things is called (\"routine\", \"hook\",\n\"stream\"), for sentences such as a bug report's."`
	Title      string          `json:"title"`
	Subtitle   string          `json:"subtitle,omitempty"`
	EmptyTitle string          `json:"emptyTitle,omitempty" desc:"EmptyTitle heads Empty, when it has a title."`
	Empty      string          `json:"empty" desc:"Empty is what its list says with nothing in it."`
	ErrorTitle string          `json:"errorTitle" desc:"ErrorTitle heads why its list couldn't be read."`
	Footer     string          `json:"footer,omitempty" desc:"Footer is what its list says under it."`
	TurnOnHelp string          `json:"turnOnHelp,omitempty" desc:"TurnOnHelp and ReviewHelp are its list rows' turn-on tooltips: when\nthere's nothing new to trust, and when there is."`
	ReviewHelp string          `json:"reviewHelp,omitempty"`
	StaleTitle string          `json:"staleTitle" desc:"StaleTitle and StaleText say that the daemon isn't updating its\nstatus, above its list."`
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
	Asked        bool   `json:"asked" desc:"Asked is whether the daemon asked the OS (the first time, macOS\nshows its prompt naming the app; after that only its settings change\nit); Why says why not."`
	Why          string `json:"why,omitempty"`
	Instructions string `json:"instructions,omitempty" desc:"Instructions say what I do now, while it isn't granted: answer the\nOS's prompt, or switch it on where it's turned on."`
}

type PermissionReport struct {
	CheckedAt   *time.Time       `json:"checkedAt,omitempty" desc:"CheckedAt is when the daemon last checked (absent: never, so every\nstate is not-checked)."`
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
