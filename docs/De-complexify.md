Back to [[Home]]. See also: [[Spec/Scope|Scope]], [[Spec/Technical Decisions|Technical Decisions]].

# De-complexify

Working notes for reducing complexity across the codebase. Line count is a heuristic, not the goal: the goal is a shorter explanation of what the app does.

1. Identify the big logical concepts: concepts used throughout the code, and user-facing flows
2. Rank them roughly by size
3. Brainstorm each, in an order chosen by relevance: can the implementation be simpler, or is there a conceptual flaw in how the problem was approached?

## Step 1: concepts

Most concepts cut across layers (engine, edge, CLI, contract, three frontends, relay), so step 2 measures each across all of them.

### Domain concepts (the model)

| # | Concept | What it is | Where it lives |
|---|---|---|---|
| 1 | Installations & stores | One code path for anything installed: add, delete, enable, trust, settings, names | `engine` installations, `edge/store`, `userfiles`, CLI installations |
| 2 | Hooks / automations | Trigger + action. A routine is a hook on the clock; the action is a prompt or a program | `engine/hook*.go`, `hooks`, `trigger.go`, `readiness.go` |
| 3 | Prompts | Dotprompt files, partials, the outcome a prompt declares | `prompts`, `llm/outcome.go` |
| 4 | Programs | An executable plus a description file; process groups and stopping | `programs`, `procgroup`, `winproc` |
| 5 | Streams & events | Programs that print events; polled or live; batching | `streams`, `engine/stream.go`, `dispatch` |
| 6 | Schedules & occurrences | Cron or day-time schedules, "when it was on", occurrence arithmetic | `occurrence`, `clock`, `edge/schedule`, `schedulecmd` |
| 7 | Gaps, catch-up, backfill, dismiss | Missed occurrences turning yellow and being resolved | `engine/gaps.go`, `catchup.go`, `gapscmd` |
| 8 | Runs & history | Run lifecycle, locks, stop requests, outcome contract, run records | `engine/run.go`, `turn.go`, `history`, `llm/record.go`, CLI runs |
| 9 | Run status & health | Red/yellow/green, `status --watch`, `validUntil`, reports | `runstatus`, `engine/reports.go`, status views, UI Indicator |
| 10 | Model backends | Claude Code, API (Genkit, OpenAI-compatible), Codex; CLI-version-pinned protocols | `llm/*` |
| 11 | Guardrails | Tool allowlist, dry runs that intercept writes | spread through `llm/run.go` and the hooks |
| 12 | Plugins & MCP connections | External or in-process plugins, the `notify` plugin, `server__tool` naming, second accounts | `plugins`, `mcp`, `pluginapi`, `plugins/notify` |
| 13 | Sign-ins & secrets | OAuth, refresh locks, a refused sign-in being marked, keyring or secrets file | `signin`, `secrets`, CLI `mcplogin`, `secretpage`, `auth` |
| 14 | Trust, dependencies & review | Approval hashes, dependencies (with `off`), dependents | `trust`, `engine` trust/dependency/dependents/review |
| 15 | OS permissions | What a plugin, program or stream declares; probed as the app | `permissions`, `engine/permissions.go` |
| 16 | Settings & config | App-wide and per-routine settings, the config file | `settings`, `config`, CLI settings, UI Settings |
| 17 | Notifications | The notify plugin, the app's own notifications, red-state notifications, acknowledging, remote ones, relay push | `notifications`, `engine` notifications, CLI, UI, tray, `relay/push` |
| 18 | Memories | Corrections I write that routines read | `memory`, `engine/memories.go` |
| 19 | Usage limit | A limit per backend | `usage` |
| 20 | Templates & template updates | Shared routines, programs, hooks, streams and apps, built from source at install; updates to installed ones | `templates`, `engine/templates*.go`, UI TemplateUpdates |
| 21 | External apps | "Apps" from templates and their holds | `apps`, `engine/externalapp.go`, `holds.go` |

### Infrastructure concepts

| # | Concept | What it is | Where it lives |
|---|---|---|---|
| 22 | Daemon / scheduler process | The long-running process, waking after sleep, the pipeline, start at login | `engine/daemon*.go`, `wake.go`, `pipeline.go`, `loginitems` |
| 23 | Setup & doctor (problems) | Guided setup, the problem model and its wording | `engine/setup.go`, `doctor.go`, `problem`, `edge/views` setup/problem words |
| 24 | Migrations | Converting old on-disk layouts, once | 13 `migrate*` files in the engine |
| 25 | Self-update & auto-update | Core, UI and relay updates, release notes | `engine/internal/update`, `Updates.swift`, `relay/update` |
| 26 | Remotes & the serve protocol | Other cores over SSH, forwarding commands to them, qualified names, syncing | `remote`, `core/serve`, `engine/remotes*.go`, CLI forwarding |
| 27 | The relay | A separate app: web UI, push, auth, a keeper process, its own updates | `relay/*` |
| 28 | The app's MCP server | CLI commands exposed as tools | CLI `mcp*.go`, `tools.go` |
| 29 | The edge: words, views, `said` | Every user-visible string and view, schedules in words | `edge/*`, `words`, `said` |
| 30 | The CLI contract | `--json` shapes, schemas, generated Swift types, the tray's mirror of them | `contracts/`, `internal/contract`, tray `contract` |
| 31 | Frontends | Three frontends over the CLI: the macOS UI (~7k lines), the tray (~1.2k) and the Fyne windows app (~7.7k) | `autonomator-ui`, `autonomator-tray` |
| 32 | Building another app on it | `autonomator.App`, `product` | `core/autonomator`, `product` |
| 33 | OS boundary & host layer | Per-OS files, `sysenv`, `osboundary`, `scripts/host/` | spread out |
| 34 | Build, CI, packaging, install | Makefile, signing, Docker for the Linux windows app, install scripts and their tests | `Makefile`, `scripts/`, `packaging/`, `install.*` |
| 35 | Small extras | Claude Code status line, bug reports, the CLI guides (`autono guide`) | `statusline`, `bugreport.go`, `guide.go` |

### User-facing flows (these cut across the concepts above)

| Flow | Concepts it touches |
|---|---|
| Install → setup → sign in | 34, 23, 13, 12, 22 |
| Add a routine → review/trust → turn on → it runs | 20, 1, 14, 15, 6, 22, 8 |
| Something goes wrong → status dot → notification → doctor | 9, 17, 23 |
| Missed runs → yellow → catch up or dismiss | 6, 7, 9 |
| Hook fires on an event | 5, 2, 8 |
| Watching other machines | 26, then 27 for the phone |
| Updating | 25, 24 |

### Heavy at first glance

- Hooks: 1.6k lines in the engine alone, and its `action` interface has 16 methods
- Migrations: 1.4k lines
- Remotes plus the relay: about 4k lines together
- Templates and external apps: about 1.4k lines in the engine
- Notifications: spread across about 7 places
- The windows app: about 6.7k lines, nearly as big as the macOS UI
- The CLI's "app" bucket: about 3.2k lines, a catch-all

## Step 2: rough sizes

Loose estimates of non-test Go and Swift lines, across every layer a concept touches, from package sizes and file names. Concepts overlap, so the numbers don't add up to the total. For scale: about 43k lines in the core, 17k in the frontends and 5k in the relay, plus about 17k lines of core tests.

| Tier | Concept | ~Lines | Where the bulk is |
|---|---|---|---|
| XL | Frontends (31) | 17k | macOS UI 8.8k, Fyne windows app 7.7k, tray 1.2k: each screen is built twice |
| XL | Remotes + serve + relay (26, 27) | 7k | relay 4.9k, `serve`/`remote`/engine remotes/CLI forwarding 2k |
| XL | Hooks, programs, prompts, runs & history (2, 3, 4, 8) | 6k | engine hooks 1.6k, CLI installations and runs 2.4k, programs 0.9k, history 0.6k, prompts 0.5k |
| XL | Model backends (10, with 11) | 5.4k | `llm`: run loop, Claude Code, Codex, Genkit/OpenAI, CLI version pinning |
| XL | Updates (25) | 4–5k | core update 1.7k, relay update 0.7k, UI `Updates.swift` 0.6k, template updates |
| L | Edge: words, views, `said` (29) | 3k | `edge/views` 2k |
| L | Setup & doctor (23) | 2.8k | setup flows in every frontend, plus engine and edge setup |
| L | Templates & template updates (20) | 2.7k | `templates`, engine templates 0.8k, UI |
| L | Streams & events (5) | 2.7k | `streams` 0.7k, engine, dispatch, UI Streams |
| L | Notifications (17) | 2.2k | spread across engine, CLI, UI, tray, relay push |
| L | Settings & config (16) | 2.1k | `settings`, `config`, CLI, UI Settings 0.7k |
| L | CLI contract (30) | 2k | `contracts/`, `internal/contract` 0.7k, the tray's mirror 1k |
| M | Daemon & login items (22) | 1.5–2k | engine daemon 0.9k, `loginitems` 0.8k |
| M | Run status & health (9) | 1.5k | `runstatus` 0.8k, reports 0.5k, UI Indicator |
| M | Sign-ins, secrets, auth (13) | 1.5k | `secrets` 0.6k, CLI `mcplogin`/`auth`, `signin` |
| M | Plugins & MCP connections (12) | 1.4k | `plugins` 0.7k, `mcp` 0.5k, `pluginapi` 0.3k |
| M | Migrations (24) | 1.4k | 13 files |
| M | Installations & stores (1) | 1.2k | engine 0.5k, `edge/store` 0.7k |
| M | Trust & review (14) | 1.2k | `trust`, engine trust/review/dependencies |
| M | The app's MCP server (28) | 1.1k | CLI `mcp*.go` |
| M | Usage limit (19) | 1k | `usage`, CLI, UI |
| M | External apps (21) | 0.9k | `apps`, `externalapp.go`, `holds.go` |
| S | OS permissions (15) | 0.9k | `permissions`, engine, UI |
| S | Gaps & catch-up (7) | 0.8k | engine gaps and catch-up |
| S | Schedules & occurrences (6) | 0.7k | `occurrence`, `clock`, `edge/schedule` |
| S | Memories (18) | 0.7k | `memory`, engine, CLI |
| S | OS boundary (33) | 0.8k | `sysenv`, `winproc`, `procgroup` |
| S | Small extras (35), building another app (32) | <0.5k each | `statusline`, bug reports, `product` |

Notes:
- The frontends are by far the biggest concept. Most of their size is the same screens built twice (SwiftUI and Fyne)
- Remotes plus the relay, and updates, are large for features at the edge of what the app does
- Gaps, catch-up and occurrences have many Technical Decisions but are small in code

## Step 3: brainstorms

### Setup, doctor, status and health

All four answer one question, "what's wrong, and what do I do about it?", over the same facts. Each answers it separately, with its own types, its own list of kinds and its own words. About 3.5k lines in the core alone, before the frontends.

| | Computed by | Its "problem" type | Its kinds | Worded in |
|---|---|---|---|---|
| Readiness | `engine.Assess` | `problem.Problem` (`What`, `Fix`, `About`, `By`, `Outcome`) | blocking or not, trusted or not, `self`, `broken`, `onlyTrust` | `problem.Spoken` |
| Status and health | `runstatus.assess`, `whyUnhealthy`, `entryState`, written on every change to `run-status.json` | `runstatus.Problem`, `Reason` (with `Target`), `Status.Problem`, `SetupLeft`, `Waiting` | health ok/error/attention/none, plus rules: `turnOnOnly`, stream grouping, remote re-prefixing, health reset | inside `runstatus` itself (`"X can't run"`, `"Finish Setup (N to do)…"`) |
| Setup | `engine.Setup`, run on every daemon pass and after every CLI command | `SetupStepFacts`: about 28 fields, half of them `json:"-"` | 10 `Step*` kinds, each with its own `State` strings | `edge/views/setupwords.go`, a switch per step kind |
| Doctor | `engine.Diagnose` | `Finding`: `Area`, `Kind`, `Why`, `WhySays`, embedding `runstatus.Problem` | 10 `Kind` strings | `edge/views/doctor.go`, a switch per kind |
| Red notifications | `notifyTurnedRed`, by comparing `Status.Red` with the `red` file | `Reason` again | keys `routine:` and `stream:` | from the status reason |

What goes wrong because of this (from reading the code; not yet confirmed by running it):
- **The verdicts disagree.** Doctor checks things status never does: secrets problems and the usage limit. Status checks things doctor reaches another way: remotes go through `remoteFindings`, and a failed last run through `lastRunFinding`, a second copy of the rule in `whyUnhealthy`. So the dot can be green while doctor fails, and a fix to one copy misses the other.
- **The same fact turns up more than once, and is held back by hand.**
  - A hook's problem becomes a status reason ("X can't run"), and also a setup "Fix X" step that counts toward "Finish Setup (N to do)". It looks like one broken routine gives two red reasons.
  - Being untrusted is avoided in two places: `TurnOn` and `turnOnOnly` hide it in status because setup covers it, and the `stepped` map in setup stops dependency problems being listed twice.
  - Migration and "left as-is" problems are both a setup step and a doctor finding, each worded separately.
- **The links between the four are strings.** Setup reaches status as a list of step titles (`SetupLeft`). Doctor's findings are picked out by `Kind` strings. Setup's steps carry `State` strings. Boundary #8 ("no kind enums") is broken in two places.
- **Every text is held twice**: `Text`/`Says`, `Fix`/`FixSays`, `Reason`/`ReasonSays`, `Detail`/`DetailSays`, `Summary`/`SummarySays`, `Problem`/`ProblemSays`. `said.Settle` and the edge reconcile each pair.
- **Health is derived but stored.** `run-status.json` keeps the verdict, so every writer has to lock it and call `recompute`: `Record`, `Sync`, `SetGaps`, `SetCatchingUp`, `ResetHealth`, `Heartbeat`, `SetRemotes`, `SetWaiting`, `SetProblem`, `SetSetup` and `MarkInterrupted`. Every CLI command also has to bring it up to date (`RecordSetup` in `cli/root.go`). Its time-based rules ("stuck", "didn't start at") are only as fresh as the last write.
- **Readiness has more flags than its decision says.** "One readiness, and problems as values" says readiness is problems only, but `Readiness` still carries `broken`, `untrusted`, `self`, `blocked`, `onlyTrust` and `trustCommand`.

The likely flaw in the model: there's no single "condition" concept. A condition would be one current fact that something is wrong, with its subject, what's wrong, its fix, how bad it is and what to open. Each of the four builds its own instead:
- status: the worst condition gives the health, and each condition gives a reason;
- doctor: every condition, plus the slow checks (`rd.Check`, probing remotes);
- setup: the conditions that have a guided action, plus the onboarding steps (templates, backend), shown as a checklist;
- red notifications: conditions that appeared or cleared since last time, keyed by subject.

With one condition list, every "don't say it twice" rule and every string kind goes away, along with the setup-titles link and the second copy of the last-run rule. Setup becomes a view of the conditions rather than a source of them, so "Finish Setup" stops being a reason of its own.

Questions to settle:
- Should setup's onboarding steps (templates, backend, Claude Code connection, plan usage) be conditions too, with "nothing installed" counted as attention? Or should setup stay a checklist that holds only those, plus links to the conditions?
- Should the verdict be stored, for frontends and remotes that watch the file, or computed whenever `status` is read?
- Should one condition have one severity everywhere? Today an untrusted routine is an error in the dot's health but only a "turn on" step in setup.

### Frontends

Three frontends show the same core, and each says again, in its own language, much of what the others say. Everything below comes from reading the code; nothing was run, so each bug is "as read".

| | Hand-written | What it is | How it reaches the core |
|---|---|---|---|
| macOS UI | ~8.8k Swift: `AutonomatorUICore` 1.7k, views 7.1k | Menu bar indicator, notifications, the one window | `CLI.swift`, `StatusStream`; types generated from `openapi.yaml` at build |
| Tray | ~2.5k Go (plus the 1k generated `contract`) | Menu, notifications; starts the windows app or a terminal | `internal/cli`; `status --watch` |
| Windows app | ~7.6k Go on Fyne | The one window on Linux and Windows, a process of its own | The tray's `internal/cli` and `contract` |
| Relay | ~4.8k Go, of which ~0.7k is its web pages | Cores' status on a phone, push | `serve` through `core/serve`; types generated into `wire` |

Already shared: the generated types (three generators from one contract), `core/serve`'s client, `contracts/examples/`, and `Action` (a command the core offers on a view, taken as is).

**What's said twice (or three times).** Pairs that follow the same rules, named on each side:

| Logic | macOS UI | Tray / windows app | Relay |
|---|---|---|---|
| Target → what a click shows | `Target` (`RunStatus.swift`) | `tray.Target` (`model.go`) | `reason()` (`pages.go`) |
| The menu's rows: top 10, running then error/attention first, local then remote, "And N more…" | `MenuRow.list` (`Remotes.swift`) | `bounded`, `rank` (`model.go`) | |
| Remote rows for the menu, re-read from `automations list` when a `rowsRevision` changes | `readRemoteRows` (`App.swift`) | `readRemote`, `remoteRows` (`controller.go`) | `refresh` (`keeper.go`) |
| Which window opening the app shows | `Lifecycle.reopenWindow` | `tray.ReopenWindow` | |
| Whether turning on needs a review | `Reviewable.needsReview` (`TurnOn.swift`) | `turnOn.needsReview` (`turnon.go`) | |
| Update state: installing, menu note, sidebar badge | `ManageUpdatesModel.installing`, `menuNote`, `MainView.badge` | `Updates.installing`, `MenuItem` (tray), `nav.UpdatesBadge`, the windows app's own poll | |
| Template updates: what's skipped when some are overridden, and closing as "not now" | `TemplateUpdates.toSkip`, `notNow` | `unticked`, `Closed` (`templateupdates.go`) | |
| Acknowledge all: list the waiting ones, ack their IDs | `NotificationsModel.acknowledgeAll` | `waitingIDs` (`notifications.go`) | |
| Sidebar badges ("N to do") | `SidebarSection.badge` | `nav.Badge` | |
| Pending until the status shows an action took effect | `PendingAction` plus a predicate per action | `pendingAction` plus the same predicates | |
| Navigation (sections, stacks, Back and Forward) | `NavigationState` | `nav.State`, a line-for-line port | |
| Settings grouped by key segments | `KeyTree` | `keyTree` | |
| Wrappers that hard-code a command's arguments | ~30 in `CLI.swift` and its extensions | ~40 in `internal/cli` | `ask` with command names |
| Supported status schema version | `supportedSchemaVersion = 3` | `SupportedSchemaVersion = 3` | `Load` checks the protocol |
| Words | 61 strings of 13+ characters identical to the Go side ("Resolve Missed Occurrences…", the catch-up and dismiss explanations, "Clipped: …", update and setup texts) | the same 61 | its own health and state words |

**Boundary breaks: the frontend decides what the core should say.**
- **Review before turning on** (implementation). Both frontends asked for a review when `turn-on` had `review`, or the view wasn't `trusted`, or a dependency was `trustedToo`. The core already says all of it in the flag: `trusted` is false while turning on would trust anything (Technical Decisions), and `review` is `!trusted`. Fix: the flag alone; `needsReview` goes from both.
- **The menu's order and its remote rows** (model). Run status carries local entries only; remote ones are re-read from `automations list` by revision and merged and ranked in each frontend. If status (or a `menu` field) gave the rows in order, `MenuRow`, `bounded`, `rank`, both remote-row caches and their revision checks go.
- **Opening the app** (model). "Setup if anything's left, else Settings" is in both `Lifecycle.reopenWindow` and `tray.ReopenWindow`, while the core's `show-app` target (the scheduler-can't-work reason, a notification with nothing to show) is mapped to Automations by all three frontends. One target in status ("what opening the app shows") would be both, and `show-app` would mean it.
- **Update state** (model). Three shapes (`UpdateStatus`, `UpdateProgress`, `UpdateOutput`) and two sources of "installing" (`status.installing`, `progress.state`), merged the same way in Swift and the tray, with the note "Updating to v…" / "v… available" and the badges "Updating" / "New" worded in each. One update state with its words, ideally followed through `status --watch`, removes the tray's `Updates` (132 lines), the Swift timers and follow loop, and the windows app's minute poll.
- **Template updates** (implementation). Which updates get skipped (`with` pulled in, blocked left out) is computed in both; `templates override <names>` could skip the rest itself.
- **Acknowledge all** (model). `notifications ack --all` leaves out remotes', so both frontends list the waiting ones and ack their IDs. `--all` could mean what the list shows.
- **Setup by kind** (model). Both branch on step kinds (`templates`, `turn-on`, a backend `setting`) and on action names (`turn-on`, `review`, `trust`, `show`, `allow`). It's the setup brainstorm's string kinds again, a layer out; with conditions, a step would carry what to show.
- **Pending predicates** (model). After `run`, `stop`, `pause`, `resume` and `turn-on`, each frontend guesses from the next statuses when the action took effect (a new `lastRun.startedAt`, `can("stop")`, `enabled` flipping), with a 30-second timeout. If an action answered once its effect is visible, or with the new view, `PendingAction`, `pendingAction` and every predicate go.
- **Old record shapes** (implementation). `AgentResult` has `calls` and, from older records, only `writes`: Swift shows writes when there are no calls, the windows app folds writes into calls. Converting old records once (boundary #9) removes both fallbacks.
- **Notification filters** (implementation). The windows app takes the filters from `paths`' section words, then turns each into flags by its name in `cli.Notifications`; Swift hard-codes `NotificationFilter` and its flags. Each filter could carry its arguments.
- **The relay's own verdict** (model). `view()` in `pages.go` decides a core's health and words itself: "Offline", "Incompatible", "Its scheduler isn't running", "Connecting", a summary fallback, health words, and a hint picked by `show-notifications` or `gaps`. The core already words the same states for remotes (`runstatus.RemoteDown`, `StateText`), but the relay can't use the edge.
- **Times.** Each frontend formats times its own way: Swift `Formats.when` (the locale's relative format), the windows app's `when` ("Today at 09:20"), the relay's `short`, `ago` and `took`; the core has `words.When` for the texts it gives.

**Bugs and inconsistencies (as read).**
- **macOS drops `review`.** `Target` has no review case, and `MainWindow.open(_:)` never passes one. A reason such as "X can't run" (`Review` true, `store.go`) opens the routine's review on Linux and only its window on macOS. macOS menu rows also ignore the entry's `target` (`open(.show(.automation(name)))`), while the tray follows it (`Target(r.Target)`).
- **`stateText` missing from `remotes list`.** The contract has it, but `remotes list`, `check` and `add` printed it empty (only `status` worded remotes), so Swift's Settings showed no state and the windows app built its own ("unreachable since … · last seen …"). Confirmed by a test.
- **Auto setup steps.** The contract says frontends run an auto step's commands; Swift takes every action (`SetupViewModel.load`), the windows app only the first, and only if it isn't a review. Today the one auto step (Claude Code's connection) has one action, so it doesn't show.
- **Run now.** Swift waits for `can("stop")` or a new `lastRun`; the windows app for `running` or a new `lastRun`. `running` is false for a stuck run, so if Stop is still offered for one, the two settle differently (not checked).
- **Unknown health: not a bug.** Swift's generated enums reject a status whose health they don't know, as the tray's `ParseStatus` does: both show "Not responding".
- **Tool calls** look different for the same record (writes folded in, or listed apart), from the fallback above.
- **Commands half offered.** Swift lists memories through the view's `memories` action but adds and removes them with hard-coded `memory add`/`rm`; the windows app hard-codes all three.

**Inside each frontend.**
- **macOS UI** (implementation). Sub-models (`TurnOn`, `SignIns`, `PermissionGranter`, `Resolve`, `BugReport`, `PendingAction`) are wired with about a dozen closures (`view`, `turnedOn`, `afterSignIn`, `asked`, `granted`, `resolved`, `reveal`, `openURL`), mostly so a sub-model can find its action on the latest view. Passing the action when it's taken would cut most of them. Updates are split between `Updates` (timers, menu item) and `ManageUpdatesModel`, over the three update shapes above.
- **Tray** (model). The tray and the windows app talk through a private protocol: `tray.Window` turns the core's `Target` into argv (`Window.Args`: `automation <name> review|gaps|run <id>`), the windows app parses it back (`window()` in `main.go`), and `screens` holds a terminal command per window kind, though the core's `Target.Command` already gives one for some targets. Passing the target as is (JSON), with the core filling `command` for every target, would leave one mapping, in the windows app. Two `status --watch` followers and two update pollers run while the window is open; that's the process split's cost, chosen in Technical Decisions.
- **Windows app** (model). `reviewed` adapts three review shapes (`HookView`, `StreamView`, `AppView`: `About` or `Description`, `Problems` or `Problem`/`Fix`) to one; Swift's `Reviewable` does the same for two. One review view from the core (boundary #8) removes both adapters.
- **Relay** (model). `keeper` is a second copy of the engine's `remoteKeeper` (`remotesync.go`): the same `linked`, `heard`, `fetchLoop`, `refresh` and `update`, over the same messages, `needStatus` and fetch delay. Technical Decisions moved the serve client into `core/serve` for exactly this reason; a follower that keeps a peer's state, status and rows could go there too, leaving each caller what it does with them (the core's notifications, the relay's push and kept files).

**What stays.** The light and pulsing (the one judgement boundary #1 allows), the OS shells (`desktop`, `winshell`, `instance`), the menu and notification plumbing, and navigation: each toolkit draws its own, and only the rules are shared.

Questions to settle:
- **Words.** Should screen words come from the core, as `paths`' sections already do for Notifications, from one generated catalog both frontends compile in, or stay twice? From the core, boundary #2 ("no caller-specific wording") holds only if both frontends say the same.
- **Actions or a client.** Should every command a screen runs be an `Action` on its view (then `CLI.swift` and `internal/cli` shrink to the app-wide commands: status, settings, updates, login items), or should a typed client be generated from `cli.yaml` for Swift and Go?
- **Actions that settle.** Can an action answer only once its effect shows in status, or answer with the new view, so no frontend guesses?
- **What status carries.** Remote rows in order, the open-app target, the update state: each saves a poll or a re-read in every frontend, and makes the status line longer. Which belong in it?
- **The relay and the core.** Should a serve follower, and the words for a remote's state, move into `core/serve` (public, standard library only), against the decision that the relay shares nothing with a core but the wire and its one client?
- **Times.** Should frontends format times themselves (in the locale), or always show the core's words, with the relay taking `words.When`'s rules?
- **Shared tests for what stays.** For rules that must stay in each frontend (navigation, mapping a target, the menu if it stays), would one set of cases in `contracts/examples/`, checked by both test suites, be worth its weight?

#### Plan

On the feature branch `frontends-decomplexify`; each phase on a branch of its own, merged into it when done, one review of the whole before `main`. Each suspected bug is confirmed first, and fixed in the phase of its area. Swift can't be built or tested on Linux: Swift changes stay as small as the fix allows and are reported unverified.

What every phase holds to:
- **The CLI is a frontend's only way to a core** (for the relay, `serve` and its protocol). Its `--json` views carry whatever any screen needs (words ready to show, targets, which actions apply now, flags such as `review`), and nothing shaped for one frontend.
- **Health, doctor, setup and status reasons will change a lot.** No phase builds on how they work today; where one touches them, it narrows what the frontends read of them, and anything that would tie into them waits (below).
- **Words come from the core, with the view they're about**, as `*Text` fields already do (`GapsText`, `StateText`, `Progress.Text`). Words that explain what the app does move when their phase touches them; a button's label stays in each frontend. No catalog.
- **A typed client is generated from `contracts/cli.yaml`**, for Swift and for Go (the tray and the windows app), and replaces the hand-written command wrappers. A view's `actions` stay, to say which actions apply now and with what flags; the screen calls them through the client.
- **`core/serve` gets no follower and no words**: the relay's copy of `remoteKeeper` stays, as Technical Decisions chose.

Phases, in order:

| # | Phase | What it removes from the explanation |
|---|---|---|
| 1 | **Clicks.** Swift's `Target` carries `review`, and the macOS menu's rows follow each entry's `target`; the `remotes` commands word each remote (`stateText`), and the windows app shows it. Bugs: macOS dropping `review`, `stateText` missing. | "macOS opens it differently", and a second wording of a remote's state |
| 2 | **Turning on.** A `turn-on` asks for a review exactly when its action has `review` (the core already sets it whenever turning on would trust anything); `needsReview` and the views' `trusted` and `trustedToo` checks go from both frontends. | A second copy of the review rule, twice |
| 3 | **The generated client.** `make contracts` writes a client per language from `cli.yaml`: a function per command, its arguments and flags typed, its `--json` output decoded into the generated types. `CLI.swift`'s wrappers and the tray's `internal/cli` command functions go; what stays is running the executable, its errors and `status --watch`. `runs show --open` answers `--json` too, so every command has one shape; the notification filters' flags sit at their call sites until phase 4. | About 70 hand-written wrappers, and every hard-coded argument list |
| 4 | **Acknowledging.** `notifications ack --all` acknowledges what `list --waiting` shows, remotes' included; each notification filter in `paths`' words carries the flags it lists with. Both frontends' list-then-ack and their filter mappings go. | Two copies of "acknowledge all" and of the filters' flags |
| 5 | **Template updates.** `templates override` takes the choice and skips the rest itself; `toSkip`, `unticked` and the second command go. | The skip rule, twice |
| 6 | **Update state.** `update status` answers with one state: installing (its tag) merged from the progress, and a short note of where it stands in words. The tray's and Swift's merging of `installing`, their notes and the badge mappings go. | Three update shapes merged three times |
| 7 | **Run records.** Old records' `writes` are converted to `calls` once (a migration); the truncation notes come from the core. Both fallbacks and both note texts go. Bug: tool calls shown differently. | The old record shape, and two copies of its words |
| 8 | **Actions that settle.** Memories (list, add, remove) are actions on the view, called through the client; an action answers once its effect shows (or with the new view), so the frontends' per-action predicates go, and `PendingAction` shrinks to a label while a command runs. Bugs: run now settling differently, memories half offered. | Every "until" predicate |
| 9 | **The Linux seam.** The core fills `command` on every target; the tray hands the windows app the target as it is, and the windows app maps it once. `Window.Args`, `window()`'s parsing and `screens` go. | A private argument protocol between the tray and its window |

Waits on the conditions decision (health, doctor, setup, status reasons):
- Frontends branching on setup step kinds and action names, and the auto-step bug (Swift takes every action, the windows app only the first)
- Which window opening the app shows (`reopenWindow`), and what `show-app` means
- The sidebar's "N to do" badge from `setupLeft`
- Ranking what matters most (running, then error or attention) and giving remote entries with the local ones, so the menus' `MenuRow`, `bounded`, `rank` and remote-row re-reads go: the rank is built on health, and the entries are run status's
- The relay's own verdict, its summary fallback and its hint
- What a remote section's header says: Swift picks a status reason, the windows app the raw state

Not planned: navigation and the light stay in each frontend; time formatting stays as it is; no shared test vectors; no follower in `core/serve` unless Borys reverses that decision.

### Open questions

- Should guardrails (11) and external apps (21) be concepts of their own, or parts of hooks and templates?
