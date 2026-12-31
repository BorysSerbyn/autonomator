package contract

import (
	"reflect"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/cli"
	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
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
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

var typeDescriptions = map[reflect.Type]string{
	reflect.TypeFor[cli.AckOutput]():                    "AckOutput is `notifications ack --json`: the notifications acknowledged (none for ones acknowledged already).",
	reflect.TypeFor[cli.CatchUpOutput]():                "CatchUpOutput is the output of `" + edge.Tree + " catch-up --json` and `" + edge.Tree + " backfill --json`.",
	reflect.TypeFor[cli.Dismissed]():                    "Dismissed is the output of `" + edge.Tree + " dismiss --json`.",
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
	reflect.TypeFor[views.PluginCheck]():                "PluginCheck is one row of `plugins check --json`.",
	reflect.TypeFor[cli.Change]():                       "Change is the output of what adds, changes or deletes an " + edge.Noun + ", stream, app or dataset (`" + edge.Tree + " create/update/delete/pause/resume`, `streams add/update/delete/pause/resume`, `apps add/update/delete`, `datasets add/update/remove`, with --json).",
	reflect.TypeFor[views.Action]():                     "Action is something that can be done to an " + edge.Noun + " or stream now, with the command that does it.",
	reflect.TypeFor[cli.RunOutput]():                    "RunOutput is `run --json` or `" + edge.Tree + " fire --json`: how the run went.",
	reflect.TypeFor[cli.SkipOutput]():                   "SkipOutput is `templates skip --json`.",
	reflect.TypeFor[cli.StartOutput]():                  "StartOutput is a run started in the background: `start --json` gives it, and `" + edge.Tree + " fire --detach --json` as RunOutput.started.",
	reflect.TypeFor[cli.StopOutput]():                   "StopOutput is `stop --json`: how the stopped run ended.",
	reflect.TypeFor[cli.VersionOutput]():                "VersionOutput is `version --json`.",
	reflect.TypeFor[views.ExternalAppScript]():          "ExternalAppScript is a script of an app or a dataset, by its checksum.",
	reflect.TypeFor[engine.KeptInstalled]():             "KeptInstalled is one thing a template needs that was installed already.",
	reflect.TypeFor[engine.Added]():                     "Added is one thing installing a template added.",
	reflect.TypeFor[engine.ClickOutput]():               "ClickOutput is `notifications open --json`: what clicking a notification shows.",
	reflect.TypeFor[views.DatasetView]():                "DatasetView is a dataset: what it keeps and where, whether it's trusted, and what relies on it.",
	reflect.TypeFor[datasets.Entry]():                   "DatasetFile is one row of `datasets files list --json`.",
	reflect.TypeFor[cli.DatasetFileChange]():            "DatasetFileChange is the output of `datasets files write/delete --json`.",
	reflect.TypeFor[views.AppView]():                    "AppView is an app: its scripts, whether it's running and trusted, what keeps it from opening, and what needs or holds it.",
	reflect.TypeFor[views.StreamView]():                 "StreamView is a stream: what it runs, its trust, the " + edge.EventNouns + " listening, and how it last went.",
	reflect.TypeFor[views.HookView]():                   "HookView is an " + edge.Noun + " (a " + edge.ClockNoun + " or a " + edge.EventNoun + "): its file, what sets it off, its settings, trust, what it depends on, and how it last went; a trust review adds what trusting it approves.",
	reflect.TypeFor[engine.CompactOutput]():             "CompactOutput is `memory compact --json`.",
	reflect.TypeFor[engine.LogFile]():                   "LogFile is one file in a logs zip.",
	reflect.TypeFor[engine.LogsOutput]():                "LogsOutput is `" + edge.Tree + " logs --json`: the zip of an " + edge.Noun + "'s recent logs, and what's in it, to show before it's shared.",
	reflect.TypeFor[engine.Overridden]():                "Overridden is one install a template update replaced.",
	reflect.TypeFor[views.PluginView]():                 "PluginView is a plugin (an MCP server): where it runs, what it depends on, and what depends on it.",
	reflect.TypeFor[views.DependencyRow]():              "DependencyRow is one thing something depends on: the thing's own view (exactly one of app, permission, signIn, stream, plugin), what declares it, and whether it's needed off.",
	reflect.TypeFor[views.DependentRow]():               "DependentRow is one " + edge.Noun + " or stream that depends on a thing, and whether it holds it off.",
	reflect.TypeFor[views.PermissionView]():             "PermissionView is a permission: what the daemon last found, how it's granted, and what needs it.",
	reflect.TypeFor[views.PermissionReport]():           "PermissionReport is what's needed, by what, and what the daemon last found (`permissions list`).",
	reflect.TypeFor[views.PermissionRequest]():          "PermissionRequest is how asking the OS for a permission went (`permissions request`).",
	reflect.TypeFor[views.ProgramView]():                "ProgramView is a program: the copy of its executable the app runs, and what its description file declares.",
	reflect.TypeFor[views.ProgramSecretView]():          "ProgramSecretView is a secret a program declares, and whether it's stored (`auth login <program>` stores it).",
	reflect.TypeFor[views.ProviderView]():               "ProviderView is a provider, what prompts can run on: how it does, what uses it, how much of it is used, its sign-in or key and its settings (one row of `providers list --json` and `providers check --json`, and what `providers add --json` gives).",
	reflect.TypeFor[views.ProviderUsage]():              "ProviderUsage is how much of a provider is used, against its limit or budgets.",
	reflect.TypeFor[views.ProviderSignInView]():         "ProviderSignInView is a provider's sign-in or key, as a row to show.",
	reflect.TypeFor[views.ProviderSetting]():            "ProviderSetting is one of a provider's settings, with its words.",
	reflect.TypeFor[views.ProviderOfferView]():          "ProviderOfferView is something that can be added as a provider on this computer (one row of `providers offers --json`).",
	reflect.TypeFor[views.ProviderStep]():               "ProviderStep is a step of installing a provider's app, and how far it got.",
	reflect.TypeFor[views.ProviderScript]():             "ProviderScript is a script that adding a provider trusts, as it comes with the app.",
	reflect.TypeFor[views.ProviderInstall]():            "ProviderInstall is `providers install --json`: each step, and why one failed. With --watch it's printed as each step starts and ends.",
	reflect.TypeFor[views.ServerTriedView]():            "ServerTriedView is `providers try --json`: what a URL answered before it's added.",
	reflect.TypeFor[cli.SignedInOutput]():               "SignedInOutput is `auth login --json`.",
	reflect.TypeFor[engine.RemoteAdded]():               "RemoteAdded is a remote just added, and the options that limit a key to its sessions.",
	reflect.TypeFor[views.RemotesView]():                "RemotesView is the remotes: each as the daemon last saw it (`remotes list --json`) or as it answered now (`remotes check --json`), and all of them in a line.",
	reflect.TypeFor[engine.ReportOutput]():              "ReportOutput is `" + edge.Tree + " report --json`: the bug report's new-issue page, filled in, and the logs to attach to it.",
	reflect.TypeFor[views.SetupOutput]():                "SetupOutput is `setup --json`: the setup problems, what only I can set up (providers, sign-ins, permissions, trusting " + edge.Nouns + " and apps).",
	reflect.TypeFor[views.SetupStep]():                  "SetupStep is one row of `setup --json`: a setup problem, with what a window says of it.",
	reflect.TypeFor[views.SetupProblem]():               "SetupProblem is one setup problem: a status reason marked setup, with the actions its fix offers.",
	reflect.TypeFor[views.SignInView]():                 "SignInView is a sign-in (one row of `auth status --json`): whether it's signed in, the command that signs in, and what needs it.",
	reflect.TypeFor[engine.StatusLineOutput]():          "StatusLineOutput is `usage statusline install|uninstall --json`.",
	reflect.TypeFor[views.StreamEvent]():                "StreamEvent is an event a stream declares, with the " + edge.EventNouns + " that act on it.",
	reflect.TypeFor[views.TemplateInfo]():               "TemplateInfo is one row of `templates list --json`.",
	reflect.TypeFor[views.TemplateUpdate]():             "TemplateUpdate is one install whose template changed: one row of `templates outdated --json`.",
	reflect.TypeFor[engine.UpdateOutput]():              "UpdateOutput is `update --json`.",
	reflect.TypeFor[engine.UpdateProgress]():            "UpdateProgress is `update progress --json`: the latest update, as it goes.",
	reflect.TypeFor[views.UpdateStatus]():               "UpdateStatus is where updates stand (`update status --json`), from what the app already knows: nothing is asked of GitHub.",
	reflect.TypeFor[history.Entry]():                    "Entry is one run's record.",
	reflect.TypeFor[history.RunsPage]():                 "RunsPage is a page of runs, newest first; Next is the run to continue before, when there are More.",
	reflect.TypeFor[history.Summary]():                  "Summary is an entry without the agent result, for listings.",
	reflect.TypeFor[automations.On]():                   "On is what a " + edge.EventNoun + " listens for: a stream's events, of one type or (no type) every type.",
	reflect.TypeFor[llm.Call]():                         "Call is one tool call a run made.",
	reflect.TypeFor[mcp.Tool]():                         "Tool is an MCP server's tool: one row of `mcp tools --json`, of a plugin's trial, and of an " + edge.Noun + "'s checked allowlist.",
	reflect.TypeFor[llm.Result]():                       "Result of a run.",
	reflect.TypeFor[loginitems.LoginItem]():             "LoginItem is one thing that starts at login.",
	reflect.TypeFor[loginitems.RunningOutput]():         "RunningOutput is `login-items start --json` and `login-items stop --json`: whether the daemon runs now, and what the command changed.",
	reflect.TypeFor[loginitems.Status]():                "Status is `login-items --json`: whether the app starts at login.",
	reflect.TypeFor[memory.Memory]():                    "Memory is one thing to remember.",
	reflect.TypeFor[notifications.File]():               "File is the notifications file: written and read by the core only.",
	reflect.TypeFor[notifications.ListedNotification](): "ListedNotification is a notification as `notifications list` gives it: with whether it waits, and the remote that made it, so frontends needn't work them out.",
	reflect.TypeFor[notifications.Notification]():       "Notification is one thing to tell me.",
	reflect.TypeFor[plugins.Trial]():                    "PluginTrial is what trying a plugin found.",
	reflect.TypeFor[programs.Execution]():               "Execution is how a program's run went: the program's section of its run's record.",
	reflect.TypeFor[serve.Hello]():                      "Hello is serve's first message.",
	reflect.TypeFor[remote.Message]():                   "Message is what serve sends: Type says which of its fields is set.",
	reflect.TypeFor[serve.Request]():                    "Request is a CLI command for serve to run.",
	reflect.TypeFor[serve.Response]():                   "Response answers the request with the same ID.",
	reflect.TypeFor[prompts.Param]():                    "Param is one " + edge.Noun + " parameter.",
	reflect.TypeFor[runstatus.CatchingUp]():             "CatchingUp is a catch-up under way: of the gaps it took, how many were caught up (Done), failed (Failed) and are still to run (Left).",
	reflect.TypeFor[runstatus.Gap]():                    "Gap is an occurrence of an " + edge.Noun + " whose runs stand alone that no run succeeded at and I didn't dismiss.",
	reflect.TypeFor[runstatus.Target]():                 "Target is where choosing something leads (a reason, a notification): its action, worked out by the core, and what it's about.",
	reflect.TypeFor[said.Text]():                        "Said is a sentence as a value: its kind, what it's about (Args) and the sentences it holds (Of); the edge words it.",
	reflect.TypeFor[views.Confirm]():                    "Confirm is what to ask before taking an action.",
	reflect.TypeFor[runstatus.Reason]():                 "Reason is one problem, the one shape every problem has: what's wrong, its fix, its severity and where choosing it leads.",
	reflect.TypeFor[runstatus.Remote]():                 "Remote is another core: how it's reached, and its state as its session last gave it (one row of `remotes list --json`, and of run status's remotes).",
	reflect.TypeFor[runstatus.Entry]():                  "Entry is one " + edge.Noun + "'s entry.",
	reflect.TypeFor[runstatus.Run]():                    "Run is one run as its record has it: the head that history's records and listings, and run status's last run, share.",
	reflect.TypeFor[runstatus.Status]():                 "Status is the whole record.",
	reflect.TypeFor[schedule.Info]():                    "Info is a schedule as frontends show it.",
	reflect.TypeFor[schedule.Picker]():                  "Picker is a schedule as days of the week and a time of day.",
	reflect.TypeFor[settings.State]():                   "State is a setting with its effective value.",
	reflect.TypeFor[templates.Build]():                  "Build is how a template's executable is built from its source when it's installed.",
	reflect.TypeFor[trust.Surface]():                    "Surface is what an " + edge.Noun + " can reach.",
	reflect.TypeFor[trust.Trigger]():                    "Trigger is what a " + edge.EventNoun + " was trusted to act on: a stream's events, of one type (empty: every type), one at a time or in batches.",
	reflect.TypeFor[usage.ModelUsage]():                 "ModelUsage is one model's weekly limit.",
	reflect.TypeFor[views.UsageReport]():                "Report is the usage of a provider against its limit.",
	reflect.TypeFor[views.UsageWindow]():                "Window is usage in one window.",
	reflect.TypeFor[occurrence.Observed]():              "Event is one thing that happened, as a stream prints it on a line of its own, and as the action of a " + edge.EventNoun + " gets it.",
}
