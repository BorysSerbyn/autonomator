Back to [[Home]]. See also: [[Complexity analysis/De-complexify|De-complexify]], [[Plans/Frontends|Plan: frontends]].

# Complexity analysis: frontends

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
- **Old record shapes** (implementation). `AgentResult` has `calls` and, from older records, only `writes`: Swift shows writes when there are no calls, the windows app folds writes into calls. Converting old records once (boundary #15) removes both fallbacks.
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
- **Windows app** (model). `reviewed` adapts three review shapes (`HookView`, `StreamView`, `AppView`: `About` or `Description`, `Problems` or `Problem`/`Fix`) to one; Swift's `Reviewable` does the same for two. One review view from the core (boundary #14) removes both adapters.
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

The plan that follows from it: [[Plans/Frontends|Plan: frontends]].
