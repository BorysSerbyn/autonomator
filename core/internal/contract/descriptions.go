package contract

import (
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/cli"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

var typeDescriptions = map[reflect.Type]string{
	reflect.TypeFor[cli.AckOutput]():                    "AckOutput is `notifications ack --json`: the notifications acknowledged (none for ones acknowledged already).",
	reflect.TypeFor[cli.CatchUpOutput]():                "CatchUpOutput is the output of `" + vocabulary.ClockNouns + " catch-up --json` and `" + vocabulary.ClockNouns + " backfill --json`.",
	reflect.TypeFor[cli.Dismissed]():                    "Dismissed is the output of `" + vocabulary.ClockNouns + " dismiss --json`.",
	reflect.TypeFor[cli.ErrorOutput]():                  "ErrorOutput is what a command given --json prints on stdout when it fails (the error line still goes to stderr, for people).",
	reflect.TypeFor[cli.GuideOutput]():                  "GuideOutput is `guide --json`: the topics (no topic given), or one topic.",
	reflect.TypeFor[cli.GuideSection]():                 "GuideSection is one section of a topic.",
	reflect.TypeFor[cli.GuideTable]():                   "GuideTable is a table the guide generates from code.",
	reflect.TypeFor[cli.GuideTopic]():                   "GuideTopic is one of the guide's topics.",
	reflect.TypeFor[cli.InstallOutput]():                "InstallOutput is `templates install --json`.",
	reflect.TypeFor[cli.MCPClient]():                    "MCPClient is one agent CLI that has the app's MCP server.",
	reflect.TypeFor[cli.MCPConnectOutput]():             "MCPConnectOutput is `mcp connect --json`: the agent CLIs installed (Claude Code at user scope, Codex in its own config) have the app's MCP server, in every folder.",
	reflect.TypeFor[cli.NotesOutput]():                  "NotesOutput is `update notes --json`: a release's notes.",
	reflect.TypeFor[cli.ExternalAppOpenOutput]():        "ExternalAppOpenOutput is `apps open --json`.",
	reflect.TypeFor[cli.OverrideOutput]():               "OverrideOutput is `templates override --json`.",
	reflect.TypeFor[cli.PathsOutput]():                  "PathsOutput is `paths --json`: where the app keeps its files.",
	reflect.TypeFor[cli.PluginChange]():                 "PluginChange is the output of `plugins add/remove --json`.",
	reflect.TypeFor[cli.PluginCheck]():                  "PluginCheck is one row of `plugins check --json`.",
	reflect.TypeFor[cli.Change]():                       "Change is the output of what adds, changes or deletes a " + vocabulary.ClockNoun + ", " + vocabulary.EventNoun + ", stream or app (`" + vocabulary.ClockNouns + "|" + vocabulary.EventNouns + " create/add/update/delete/pause/resume`, `streams add/update/delete/pause/resume`, `apps add/update/delete`, with --json).",
	reflect.TypeFor[engine.Action]():                    "Action is something that can be done to a " + vocabulary.ClockNoun + ", " + vocabulary.EventNoun + " or stream now, with the command that does it.",
	reflect.TypeFor[cli.RunOutput]():                    "RunOutput is `run --json` or `" + vocabulary.EventNouns + " fire --json`: how the run went.",
	reflect.TypeFor[cli.SkipOutput]():                   "SkipOutput is `templates skip --json`.",
	reflect.TypeFor[cli.StartOutput]():                  "StartOutput is a run started in the background: `start --json` gives it, and `" + vocabulary.EventNouns + " fire --detach --json` as RunOutput.started.",
	reflect.TypeFor[cli.StopOutput]():                   "StopOutput is `stop --json`: how the stopped run ended.",
	reflect.TypeFor[cli.VersionOutput]():                "VersionOutput is `version --json`.",
	reflect.TypeFor[engine.ExternalAppScript]():         "ExternalAppScript is an app's start or stop script, by its checksum.",
	reflect.TypeFor[engine.Added]():                     "Added is one thing installing a template added.",
	reflect.TypeFor[engine.ClickOutput]():               "ClickOutput is `notifications open --json`: what clicking a notification shows.",
	reflect.TypeFor[engine.AppView]():                   "AppView is an app: its scripts, whether it's running and trusted, what keeps it from opening, and what needs or holds it.",
	reflect.TypeFor[engine.StreamView]():                "StreamView is a stream: what it runs, its trust, the " + vocabulary.EventNouns + " listening, and how it last went.",
	reflect.TypeFor[engine.HookView]():                  "HookView is a " + vocabulary.ClockNoun + " or a " + vocabulary.EventNoun + ": its file, what sets it off, its settings, trust, what it depends on, and how it last went; a trust review adds what trusting it approves.",
	reflect.TypeFor[engine.CompactOutput]():             "CompactOutput is `memory compact --json`.",
	reflect.TypeFor[engine.DoctorOutput]():              "DoctorOutput is `doctor --json`.",
	reflect.TypeFor[engine.Finding]():                   "Finding is one problem doctor found, with what fixes it: the problem, and what it's about.",
	reflect.TypeFor[engine.LogFile]():                   "LogFile is one file in a logs zip.",
	reflect.TypeFor[engine.LogsOutput]():                "LogsOutput is `" + vocabulary.ClockNouns + " logs --json`: the zip of a " + vocabulary.ClockNoun + "'s recent logs, and what's in it, to show before it's shared.",
	reflect.TypeFor[engine.Overridden]():                "Overridden is one install a template update replaced.",
	reflect.TypeFor[engine.PluginView]():                "PluginView is a plugin (an MCP server): where it runs, what it depends on, and what depends on it.",
	reflect.TypeFor[engine.DependencyRow]():             "DependencyRow is one thing something depends on: the thing's own view (exactly one of app, permission, signIn, stream, plugin), what declares it, and whether it's needed off.",
	reflect.TypeFor[engine.DependentRow]():              "DependentRow is one " + vocabulary.ClockNoun + " or stream that depends on a thing, and whether it holds it off.",
	reflect.TypeFor[engine.PermissionView]():            "PermissionView is a permission: what the scheduler last found, how it's granted, and what needs it.",
	reflect.TypeFor[engine.PermissionReport]():          "PermissionReport is what's needed, by what, and what the scheduler last found (`permissions list`).",
	reflect.TypeFor[engine.PermissionRequest]():         "PermissionRequest is how asking the OS for a permission went (`permissions request`).",
	reflect.TypeFor[engine.ProgramView]():               "ProgramView is a program: the copy of its executable the app runs, and what its description file declares.",
	reflect.TypeFor[engine.ProgramSecretView]():         "ProgramSecretView is a secret a program declares, and whether it's stored (`auth login <program>` stores it).",
	reflect.TypeFor[engine.RemoteAdded]():               "RemoteAdded is a remote just added, and the options that limit a key to its sessions.",
	reflect.TypeFor[engine.RemotesCheck]():              "RemotesCheck is each remote as it answered now, and what keeps the scheduler's ssh from the SSH agent.",
	reflect.TypeFor[engine.ReportOutput]():              "ReportOutput is `" + vocabulary.ClockNouns + " report --json`: the bug report's new-issue page, filled in, and the logs to attach to it.",
	reflect.TypeFor[engine.SetupOutput]():               "SetupOutput is `setup --json`: every step, in order of kind (templates, backend, plan usage, Claude Code's MCP connection, " + vocabulary.ClockNouns + " to fix, what they depend on (apps, permissions, sign-ins), " + vocabulary.ClockNouns + " to turn on).",
	reflect.TypeFor[engine.SetupStep]():                 "SetupStep is one thing first-run setup covers.",
	reflect.TypeFor[engine.SignInView]():                "SignInView is a sign-in (one row of `auth status --json`): whether it's signed in, the command that signs in, and what needs it.",
	reflect.TypeFor[engine.StatusLineOutput]():          "StatusLineOutput is `usage statusline install|uninstall --json`.",
	reflect.TypeFor[engine.StreamEvent]():               "StreamEvent is an event a stream declares, with the " + vocabulary.ClockNouns + " that act on it.",
	reflect.TypeFor[engine.TemplateInfo]():              "TemplateInfo is one row of `templates list --json`.",
	reflect.TypeFor[engine.TemplateUpdate]():            "TemplateUpdate is one install whose template changed: one row of `templates outdated --json`.",
	reflect.TypeFor[engine.UpdateOutput]():              "UpdateOutput is `update --json`.",
	reflect.TypeFor[engine.UpdateProgress]():            "UpdateProgress is `update progress --json`: the latest update, as it goes.",
	reflect.TypeFor[engine.UpdateStatus]():              "UpdateStatus is where updates stand (`update status --json`), from what the app already knows: nothing is asked of GitHub.",
	reflect.TypeFor[history.Entry]():                    "Entry is one run's record.",
	reflect.TypeFor[history.RunsPage]():                 "RunsPage is a page of runs, newest first; Next is the run to continue before, when there are More.",
	reflect.TypeFor[history.Summary]():                  "Summary is an entry without the agent result, for listings.",
	reflect.TypeFor[hooks.On]():                         "On is what a " + vocabulary.EventNoun + " listens for: a stream's events, of one type or (no type) every type.",
	reflect.TypeFor[llm.Call]():                         "Call is one tool call a run made.",
	reflect.TypeFor[mcp.Tool]():                         "Tool is an MCP server's tool: one row of `mcp tools --json`, of a plugin's trial, and of a " + vocabulary.ClockNoun + "'s checked allowlist.",
	reflect.TypeFor[llm.Result]():                       "Result of a run.",
	reflect.TypeFor[llm.Write]():                        "Write is a side-effecting tool call (intercepted in dry-run).",
	reflect.TypeFor[loginitems.LoginItem]():             "LoginItem is one thing that starts at login.",
	reflect.TypeFor[loginitems.RunningOutput]():         "RunningOutput is `login-items start --json` and `login-items stop --json`: whether the scheduler runs now, and what the command changed.",
	reflect.TypeFor[loginitems.Status]():                "Status is `login-items --json`: whether the app starts at login.",
	reflect.TypeFor[memory.Memory]():                    "Memory is one thing to remember.",
	reflect.TypeFor[notifications.File]():               "File is the notifications file: written and read by the core only.",
	reflect.TypeFor[notifications.ListedNotification](): "ListedNotification is a notification as `notifications list` gives it: with whether it waits, and the remote that made it, so frontends needn't work them out.",
	reflect.TypeFor[notifications.Notification]():       "Notification is one thing to tell me.",
	reflect.TypeFor[notifications.Window]():             "Window is a bounded part of a core's notifications: the newest WindowSize, the oldest WindowSize waiting, and how many there are, and waiting.",
	reflect.TypeFor[plugins.Trial]():                    "PluginTrial is what trying a plugin found.",
	reflect.TypeFor[programs.Execution]():               "Execution is how a program's run went: the program's section of its run's record.",
	reflect.TypeFor[remote.Hello]():                     "Hello is serve's first message.",
	reflect.TypeFor[remote.Message]():                   "Message is what serve sends: Type says which of its fields is set.",
	reflect.TypeFor[remote.Request]():                   "Request is a CLI command for serve to run.",
	reflect.TypeFor[remote.Response]():                  "Response answers the request with the same ID.",
	reflect.TypeFor[prompts.Param]():                    "Param is one " + vocabulary.ClockNoun + " parameter.",
	reflect.TypeFor[runstatus.CatchingUp]():             "CatchingUp is a catch-up under way: of the gaps it took, how many were caught up (Done), failed (Failed) and are still to run (Left).",
	reflect.TypeFor[runstatus.Gap]():                    "Gap is an occurrence of a " + vocabulary.ClockNoun + " whose runs stand alone that no run succeeded at and I didn't dismiss.",
	reflect.TypeFor[runstatus.Target]():                 "Target is where choosing something leads (a reason, a notification): its action, worked out by the core, and what it's about.",
	reflect.TypeFor[runstatus.Problem]():                "Problem is one thing wrong, as a value: what, its fix, and whether it's its own trust or its stream's.",
	reflect.TypeFor[engine.Confirm]():                   "Confirm is what to ask before taking an action.",
	reflect.TypeFor[engine.SetupGroup]():                "SetupGroup is a group setup's steps are shown in, with its progress.",
	reflect.TypeFor[runstatus.Reason]():                 "Reason is one thing making health error, or (Acknowledge) attention.",
	reflect.TypeFor[runstatus.Remote]():                 "Remote is another core: how it's reached, and its state as its session last gave it (one row of `remotes list --json`, and of run status's remotes).",
	reflect.TypeFor[runstatus.Entry]():                  vocabulary.ClockTitle + " is one " + vocabulary.ClockNoun + "'s entry.",
	reflect.TypeFor[runstatus.Run]():                    "Run is one run as its record has it: the head that history's records and listings, and run status's last run, share.",
	reflect.TypeFor[runstatus.Status]():                 "Status is the whole record.",
	reflect.TypeFor[runstatus.Waiting]():                "Waiting is a notification waiting for me to acknowledge it.",
	reflect.TypeFor[schedule.Info]():                    "Info is a schedule as frontends show it.",
	reflect.TypeFor[schedule.Picker]():                  "Picker is a schedule as days of the week and a time of day.",
	reflect.TypeFor[settings.State]():                   "State is a setting with its effective value.",
	reflect.TypeFor[templates.Build]():                  "Build is how a template's executable is built from its source when it's installed.",
	reflect.TypeFor[trust.Surface]():                    "Surface is what a " + vocabulary.ClockNoun + " can reach.",
	reflect.TypeFor[trust.Trigger]():                    "Trigger is what a " + vocabulary.ClockNoun + " on events was trusted to act on: a stream's events, of one type (empty: every type), one at a time or in batches.",
	reflect.TypeFor[usage.ModelUsage]():                 "ModelUsage is one model's weekly limit.",
	reflect.TypeFor[usage.Report]():                     "Report is usage against the limit, for the backend in use.",
	reflect.TypeFor[usage.Window]():                     "Window is usage in one window.",
	reflect.TypeFor[occurrence.Observed]():              "Event is one thing that happened, as a stream prints it on a line of its own, and as the action of a " + vocabulary.ClockNoun + " on events gets it.",
}
