package contract

import (
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/cli"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/loginitems"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

var typeDescriptions = map[reflect.Type]string{
	reflect.TypeFor[cli.AckOutput]():                    "AckOutput is `notifications ack --json`: the notifications acknowledged (none for ones acknowledged already).",
	reflect.TypeFor[cli.AuthStatus]():                   "AuthStatus is one row of `auth status --json`.",
	reflect.TypeFor[cli.CatchUpOutput]():                "CatchUpOutput is the output of `routines catch-up`, `routines backfill` and `hooks catch-up --json`.",
	reflect.TypeFor[cli.ClickOutput]():                  "ClickOutput is `notifications open --json`: what clicking a notification shows.",
	reflect.TypeFor[cli.CompactOutput]():                "CompactOutput is `memory compact --json`.",
	reflect.TypeFor[cli.Dismissed]():                    "Dismissed is the output of `routines dismiss` and `hooks dismiss --json`.",
	reflect.TypeFor[cli.DoctorOutput]():                 "DoctorOutput is `doctor --json`.",
	reflect.TypeFor[cli.ErrorOutput]():                  "ErrorOutput is what a command given --json prints on stdout when it fails (the error line still goes to stderr, for people).",
	reflect.TypeFor[cli.Finding]():                      "Finding is one problem doctor found, with what fixes it.",
	reflect.TypeFor[cli.GuideOutput]():                  "GuideOutput is `guide --json`: the topics (no topic given), or one topic.",
	reflect.TypeFor[cli.GuideSection]():                 "GuideSection is one section of a topic.",
	reflect.TypeFor[cli.GuideTable]():                   "GuideTable is a table the guide generates from code.",
	reflect.TypeFor[cli.GuideTopic]():                   "GuideTopic is one of the guide's topics.",
	reflect.TypeFor[cli.HookChange]():                   "HookChange is the output of `hooks add/update/delete/pause/resume --json`.",
	reflect.TypeFor[cli.HookDetail]():                   "HookDetail is `hooks show --json`: a hook with its file's source and its watcher.",
	reflect.TypeFor[cli.HookInfo]():                     "HookInfo is one row of `hooks list --json`: a hook with its effective settings and last run.",
	reflect.TypeFor[cli.InstallOutput]():                "InstallOutput is `templates install --json`.",
	reflect.TypeFor[cli.LogFile]():                      "LogFile is one file in a logs zip.",
	reflect.TypeFor[cli.LogsOutput]():                   "LogsOutput is `routines logs --json` and `hooks logs --json`: the zip of a routine's or hook's recent logs, and what's in it, to show before it's shared.",
	reflect.TypeFor[cli.MCPClient]():                    "MCPClient is one agent CLI that has the app's MCP server.",
	reflect.TypeFor[cli.MCPConnectOutput]():             "MCPConnectOutput is `mcp connect --json`: the agent CLIs installed (Claude Code at user scope, Codex in its own config) have the app's MCP server, in every folder.",
	reflect.TypeFor[cli.NotesOutput]():                  "NotesOutput is `update notes --json`: a release's notes.",
	reflect.TypeFor[cli.OpenAppOutput]():                "OpenAppOutput is `plugins open-app --json`.",
	reflect.TypeFor[cli.OverrideOutput]():               "OverrideOutput is `templates override --json`.",
	reflect.TypeFor[cli.PathsOutput]():                  "PathsOutput is `paths --json`: where the app keeps its files.",
	reflect.TypeFor[cli.PluginApp]():                    "PluginApp is a desktop app a plugin needs running, and whether it is.",
	reflect.TypeFor[cli.PluginChange]():                 "PluginChange is the output of `plugins add/remove --json`.",
	reflect.TypeFor[cli.PluginCheck]():                  "PluginCheck is one row of `plugins check --json`.",
	reflect.TypeFor[cli.PluginInfo]():                   "PluginInfo is one row of `plugins list --json`.",
	reflect.TypeFor[cli.ProgramInfo]():                  "ProgramInfo is a program's section of its routine row: the copy of its executable the app runs, and what its description file declares.",
	reflect.TypeFor[cli.ProgramSecret]():                "ProgramSecret is a secret a program declares, and whether it's stored (`auth login <program>` stores it).",
	reflect.TypeFor[cli.ReportOutput]():                 "ReportOutput is `routines report --json` and `hooks report --json`: the bug report's new-issue page, filled in, and the logs to attach to it.",
	reflect.TypeFor[cli.RoutineChange]():                "RoutineChange is the output of `routines create/update/delete --json`.",
	reflect.TypeFor[cli.RoutineCheck]():                 "RoutineCheck is one row of `routines check --json`.",
	reflect.TypeFor[cli.RoutineDetail]():                "RoutineDetail is `routines show --json`: a routine of either kind with its file's source.",
	reflect.TypeFor[cli.RoutineInfo]():                  "RoutineInfo is one row of `routines list --json`: a routine of either kind with its effective settings (file values overridden by settings).",
	reflect.TypeFor[cli.RunOutput]():                    "RunOutput is `run --json`: how the run went.",
	reflect.TypeFor[cli.SkipOutput]():                   "SkipOutput is `templates skip --json`.",
	reflect.TypeFor[cli.StartOutput]():                  "StartOutput is `start --json`: a run started in the background.",
	reflect.TypeFor[cli.StatusLineOutput]():             "StatusLineOutput is `usage statusline install|uninstall --json`.",
	reflect.TypeFor[cli.StopOutput]():                   "StopOutput is `stop --json`: how the stopped run ended.",
	reflect.TypeFor[cli.ToolInfo]():                     "ToolInfo is one row of `mcp tools --json`.",
	reflect.TypeFor[cli.TrustOutput]():                  "TrustOutput is `routines trust --json`.",
	reflect.TypeFor[cli.UpdateOutput]():                 "UpdateOutput is `update --json`.",
	reflect.TypeFor[cli.UpdateProgress]():               "UpdateProgress is `update progress --json`: the latest update, as it goes.",
	reflect.TypeFor[cli.VersionOutput]():                "VersionOutput is `version --json`.",
	reflect.TypeFor[cli.WatcherChange]():                "WatcherChange is the output of `watchers add/update/delete/pause/resume --json`.",
	reflect.TypeFor[cli.WatcherDetail]():                "WatcherDetail is `watchers show --json`: a watcher with its description file's source.",
	reflect.TypeFor[cli.WatcherInfo]():                  "WatcherInfo is one row of `watchers list --json`.",
	reflect.TypeFor[cli.WatcherTrust]():                 "WatcherTrust is a hook's watcher in the hook's review: whether it's trusted, and what trusting it approves.",
	reflect.TypeFor[cli.WatcherTrustOutput]():           "WatcherTrustOutput is `watchers trust --json`.",
	reflect.TypeFor[engine.Added]():                     "Added is one thing installing a template added.",
	reflect.TypeFor[engine.Overridden]():                "Overridden is one install a template update replaced.",
	reflect.TypeFor[engine.PermissionNeed]():            "PermissionNeed is a permission something needs, what declares it, and what the scheduler last found.",
	reflect.TypeFor[engine.PermissionReport]():          "PermissionReport is what's needed, by what, and what the scheduler last found (`permissions list`).",
	reflect.TypeFor[engine.PermissionRequest]():         "PermissionRequest is how asking the OS for a permission went (`permissions request`).",
	reflect.TypeFor[engine.PermissionSource]():          "PermissionSource is what declares a permission something needs: a plugin it uses, its own program (a program's, a program hook's) or its watcher.",
	reflect.TypeFor[engine.PermissionStatus]():          "PermissionStatus is a permission, what the scheduler last found, and everything that needs it (By: what declares it for any of them).",
	reflect.TypeFor[engine.PermissionUse]():             "PermissionUse is something that needs a permission: a routine (LLM), a program, a hook or a watcher.",
	reflect.TypeFor[engine.RemoteAdded]():               "RemoteAdded is a remote just added, and the options that limit a key to its sessions.",
	reflect.TypeFor[engine.RemoteInfo]():                "RemoteInfo is a remote as `remotes list` shows it.",
	reflect.TypeFor[engine.RemotesCheck]():              "RemotesCheck is each remote as it answered now, and what keeps the scheduler's ssh from the SSH agent.",
	reflect.TypeFor[engine.SetupOutput]():               "SetupOutput is `setup --json`: every step, in order of kind (templates, backend, plan usage, Claude Code's MCP connection, routines to fix, sign-ins, routines to turn on).",
	reflect.TypeFor[engine.SetupStep]():                 "SetupStep is one thing first-run setup covers.",
	reflect.TypeFor[engine.SignInNeed]():                "SignInNeed is a sign-in still needed: `auth login <name> --kind <kind>`.",
	reflect.TypeFor[engine.TemplateInfo]():              "TemplateInfo is one row of `templates list --json`.",
	reflect.TypeFor[engine.TemplateUpdate]():            "TemplateUpdate is one install whose template changed: one row of `templates outdated --json`.",
	reflect.TypeFor[engine.TemplateWatcher]():           "TemplateWatcher is the watcher template a hook template comes with.",
	reflect.TypeFor[engine.UpdateStatus]():              "UpdateStatus is where updates stand (`update status --json`), from what the app already knows: nothing is asked of GitHub.",
	reflect.TypeFor[engine.WatcherEvent]():              "WatcherEvent is an event a watcher declares, with the hooks that act on it.",
	reflect.TypeFor[history.Entry]():                    "Entry is one run's record.",
	reflect.TypeFor[history.RunsPage]():                 "RunsPage is a page of runs, newest first; Next is the run to continue before, when there are More.",
	reflect.TypeFor[history.Summary]():                  "Summary is an entry without the agent result, for listings.",
	reflect.TypeFor[hooks.On]():                         "On is what a hook listens for: a watcher's events, of one type or (no type) every type.",
	reflect.TypeFor[llm.Call]():                         "Call is one tool call a run made.",
	reflect.TypeFor[llm.CheckedTool]():                  "CheckedTool is an allowlisted tool as a routine would get it.",
	reflect.TypeFor[llm.Result]():                       "Result of a run.",
	reflect.TypeFor[llm.Write]():                        "Write is a side-effecting tool call (intercepted in dry-run).",
	reflect.TypeFor[loginitems.LoginItem]():             "LoginItem is one thing that starts at login.",
	reflect.TypeFor[loginitems.RunningOutput]():         "RunningOutput is `login-items start --json` and `login-items stop --json`: whether the scheduler runs now, and what the command changed.",
	reflect.TypeFor[loginitems.Status]():                "Status is `login-items --json`: whether the app starts at login.",
	reflect.TypeFor[memory.Memory]():                    "Memory is one thing to remember.",
	reflect.TypeFor[notifications.File]():               "File is the notifications file: written and read by the core only.",
	reflect.TypeFor[notifications.ListedNotification](): "ListedNotification is a notification as `notifications list` gives it: with its source and whether it waits, so frontends needn't work them out.",
	reflect.TypeFor[notifications.Notification]():       "Notification is one thing to tell me.",
	reflect.TypeFor[notifications.Window]():             "Window is a bounded part of a core's notifications: the newest WindowSize, the oldest WindowSize waiting, and how many there are, and waiting.",
	reflect.TypeFor[plugins.Tool]():                     "PluginTool is one of a plugin's tools, as a routine would see it.",
	reflect.TypeFor[plugins.Trial]():                    "PluginTrial is what trying a plugin found.",
	reflect.TypeFor[programs.Execution]():               "Execution is how a program's run went: the program's section of its run's record.",
	reflect.TypeFor[remote.Hello]():                     "Hello is serve's first message.",
	reflect.TypeFor[remote.Message]():                   "Message is what serve sends: Type says which of its fields is set.",
	reflect.TypeFor[remote.Request]():                   "Request is a CLI command for serve to run.",
	reflect.TypeFor[remote.Response]():                  "Response answers the request with the same ID.",
	reflect.TypeFor[routines.Param]():                   "Param is one routine parameter.",
	reflect.TypeFor[runstatus.CatchingUp]():             "CatchingUp is a catch-up under way: of the gaps it took, how many were caught up (Done), failed (Failed) and are still to run (Left).",
	reflect.TypeFor[runstatus.Gap]():                    "Gap is an occurrence of a routine or a hook whose runs stand alone that no run succeeded at and I didn't dismiss.",
	reflect.TypeFor[runstatus.Reason]():                 "Reason is one thing making health error, or (Acknowledge) attention.",
	reflect.TypeFor[runstatus.Remote]():                 "Remote is another core's state as its session last gave it.",
	reflect.TypeFor[runstatus.Routine]():                "Routine is one routine's entry.",
	reflect.TypeFor[runstatus.Run]():                    "Run is the most recent run of a routine.",
	reflect.TypeFor[runstatus.Status]():                 "Status is the whole record.",
	reflect.TypeFor[runstatus.Waiting]():                "Waiting is a notification waiting for me to acknowledge it.",
	reflect.TypeFor[schedule.Info]():                    "Info is a schedule as frontends show it.",
	reflect.TypeFor[schedule.Picker]():                  "Picker is a schedule as days of the week and a time of day.",
	reflect.TypeFor[settings.State]():                   "State is a setting with its effective value.",
	reflect.TypeFor[templates.Build]():                  "Build is how a template's executable is built from its source when it's installed.",
	reflect.TypeFor[trust.Surface]():                    "Surface is what a routine can reach.",
	reflect.TypeFor[trust.Trigger]():                    "Trigger is what a hook was trusted to act on: a watcher's events, of one type (empty: every type), one at a time or in batches.",
	reflect.TypeFor[usage.ModelUsage]():                 "ModelUsage is one model's weekly limit.",
	reflect.TypeFor[usage.Report]():                     "Report is usage against the limit, for the backend in use.",
	reflect.TypeFor[usage.Window]():                     "Window is usage in one window.",
	reflect.TypeFor[occurrence.Observed]():              "Event is one thing that happened, as a watcher prints it on a line of its own, and as a hook's action gets it.",
}
