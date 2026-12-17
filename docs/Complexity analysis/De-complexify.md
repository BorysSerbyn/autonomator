Back to [[Home]]. See also: [[Complexity analysis/Frontends|Complexity analysis: frontends]], [[Spec/Scope|Scope]], [[Spec/Technical Decisions|Technical Decisions]].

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
- **The links between the four are strings.** Setup reaches status as a list of step titles (`SetupLeft`). Doctor's findings are picked out by `Kind` strings. Setup's steps carry `State` strings. Boundary #14 ("no kind enums") is broken in two places.
- **Every text is held twice**: `Text`/`Says`, `Fix`/`FixSays`, `Reason`/`ReasonSays`, `Detail`/`DetailSays`, `Summary`/`SummarySays`, `Problem`/`ProblemSays`. `said.Settle` and the edge reconcile each pair.
- **Health is derived but stored.** `run-status.json` keeps the verdict, so every writer has to lock it and call `recompute`: `Record`, `Sync`, `SetGaps`, `SetCatchingUp`, `ResetHealth`, `Heartbeat`, `SetRemotes`, `SetWaiting`, `SetProblem`, `SetSetup` and `MarkInterrupted`. Every CLI command also has to bring it up to date (`RecordSetup` in `cli/root.go`). Its time-based rules ("stuck", "didn't start at") are only as fresh as the last write.
- **Readiness has more flags than its decision says.** "One readiness, and problems as values" says readiness is problems only, but `Readiness` still carries `broken`, `untrusted`, `self`, `blocked`, `onlyTrust` and `trustCommand`.

The flaw in the model: there's no single concept of a problem. Each of the four builds its own.

The design and its plan: [[Plans/Problems|Plan: problems, and a tree of statuses]].

### Frontends

In its own page: [[Complexity analysis/Frontends|Complexity analysis: frontends]], with its plan in [[Plans/Frontends|Plan: frontends]].

### Open questions

- Should guardrails (11) and external apps (21) be concepts of their own, or parts of hooks and templates?
