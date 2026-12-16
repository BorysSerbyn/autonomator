Back to [[Home]]. See also: [[Complexity analysis/De-complexify|De-complexify]], [[Spec/Technical Decisions|Technical Decisions]].

# Plan: problems, and a tree of statuses

Setup, doctor, status and health rebuilt on one concept: a problem. Why, and what's wrong today: [[Complexity analysis/De-complexify#Setup, doctor, status and health|De-complexify]]. In progress on the feature branch `problems`.

## The design: problems, and a tree of statuses

**A problem** is one thing that's wrong right now and harms the app's health. There's one blueprint for all of them, and it has no kind field:

| Field | What it holds |
|---|---|
| on | the thing that's broken: a node in the dependency graph, or the app itself |
| what | what's wrong, as one value (`said.Text`), worded at the edge |
| fix | the command or click target that fixes it |
| severity | `error` (red) or `attention` (yellow) |
| setup | true for a one-time step only I can take before the app can do its job: sign in, allow a permission, choose a backend, trust something new. A failed run, a stuck run or an unreachable remote is never setup |

Rules:
- **No kind fields.** A field is allowed only if every consumer can handle it without knowing which problem it's looking at. Severity and setup pass that test; doctor's `Kind` and setup's `State` don't.
- **Everything is a problem.** If something shows in doctor or setup but doesn't affect health, that's a bug.
- **Problems are never stored or cleared.** They're worked out again from each node's current definition and state each time. History is part of that state (runs, gaps, acknowledgements), so a problem ends when the facts change: a later run succeeds, I acknowledge, I sign in. The blueprint knows nothing about state or history; only the thing a problem is on knows how to produce it.
- **Each text is held once**, as a value. The `Text`/`Says` pairs go.
- **"Can it run?" stays the scheduler's question,** answered by readiness. It isn't part of a problem.

**A tree of statuses.** A problem lives on the thing that's broken, and status is worked out up the dependency graph:
- each thing (sign-in, permission, stream, plugin, app, program, automation) has its own problems;
- an automation's status is the worst of its own problems (from its runs) and its dependencies' statuses, so it turns red before a run fails, and the fix is offered ahead of time;
- the top status is the worst of the automations, the app's own problems (scheduler, backend, data folder, secrets, usage limit) and the remotes' top statuses;
- "why is it red" is answered by walking down to the problem at the bottom, and a problem shared by many automations is shown once.

**Every node has a definition and a state.** The app (the root), each automation, each dependency, each remote and each gatherer is a node:
- its **definition** is what I wrote: an automation's file, a plugin's config, a setting;
- its **state** is what the app knows about it right now: a sign-in signed in or refused, a permission granted, a server reachable, an automation's last run, gaps and trust approval, a gatherer's last error.

There are no "facts" apart from the nodes: everything a judgement needs is the node's own definition and state.

**Every node implements one interface:**

```go
type Node interface {
    Name() string
    Target() runstatus.Target  // where clicking it takes me
    Problems() []problem.Problem
    Below() []Node
}
```

- **A node judges only its own definition and state.** `Problems` takes nothing, returns values, and can't write or make a slow call: a node holds values, not the app. A run's outcome is part of its automation's state, so a failed run is one of the automation's own problems.
- **A node gives its inputs, never its verdict.** Status is one generic walk: the worst severity over a node and everything below it. No node works out its own status, so no two can disagree on what red means.
- **`Below` is only what's directly below a node,** never its whole subtree. Reaching the bottom is one recursive function, the same walk that works out status and "why is it red". It visits a node shared by many paths once.
- **The dependency graph and the tree are one graph.** `Below` is the dependency edge: for an automation or a dependency, its dependencies. Only the app, the remotes and the gatherers aren't dependencies, and the app's `Below` is the automations that are on, the remotes and the gatherers. Everything that follows edges is a walk over this one graph: status (the worst problem below), trust (what turning on would also trust), resolving a run (what must be ready first), and dependents (the same edges reversed). A walk's own rules stay in the walk, not in the edges: status stops below an unmet thing and leaves paused automations out, while trust and resolving see the whole graph.
- **A node doesn't say who a problem is on.** The walk sets `On` to the node it asked.

**The daemon owns state, and judges.**
- **Gathered state lives in the daemon's memory.** A gatherer finds out what talks to something outside our own files (another process, the OS, the network) and writes it onto the nodes it covers. The daemon is its only writer.
- **Recorded state stays on disk:** runs, gaps, trust approvals, acknowledgements. It can't be gathered again after a restart. The commands that change it today keep writing it, then tell the daemon.
- **Only the daemon builds the graph and judges it.** `status`, `doctor` and `setup` ask the daemon for the tree through the serve protocol (`autono serve`, as remotes and the relay already do), and `status --watch` relays the daemon's events. Nothing else works the tree out.
- **`doctor`, and setup's check, ask the daemon to run every gatherer now,** wait for them, then ask for the tree.
- **A command that changes something** (signing in, trusting, connecting Claude Code) tells the daemon, which gathers what it affects again and judges.
- **On start, the daemon runs every gatherer once before its first judgement,** so a restart never shows a wrong status, only a short "checking".
- **When the daemon isn't running, there's no state to ask for.** Commands say the scheduler isn't running and how to start it; that's `doctor`'s diagnosis then. Other commands (adding automations, settings, editing files) keep working on files as they do now.

**Gatherers.**
- **There's one gatherer per kind of slow fact, and the app defines them all:** the backend CLI, the Claude Code connection, plan usage, OS permissions, MCP servers and remotes. Users never define one, and installing something never starts one. Each time it runs, a gatherer reads the current set it covers (the installed plugins, the configured remotes), checks them side by side, and writes each item's state onto its node. Errors are per item, so one server that can't be reached doesn't blind the rest. The remotes' gatherer is what the engine's `remoteKeeper` already is: a live session per remote.

  ```go
  type Gatherer interface {
      Name() string
      Every() time.Duration          // how often it's due
      Gather(ctx context.Context)    // writes what it finds onto the nodes it covers
  }
  ```

- **Gatherers share the clock, not the hook interface.** The daemon schedules them with the same clock and dispatcher as automations. They aren't hooks: a hook is an installation (a file, trust, settings, lists, history), and its action is a prompt or a program.
- **"Couldn't ask" isn't "the answer is bad".** Each kind of gatherer decides which of its errors mean it couldn't find out (the `claude` CLI crashed, a probe timed out) and which are the answer (a server that's down, a permission that's denied). A bad answer is the item's state, and a problem on its node, red if it should be. Couldn't ask leaves the item's state as it was, and the gatherer writes the error onto its own node: an `attention` problem on the app ("can't check X"), gone as soon as it succeeds again.
- **Every status change leaves a trace.** Each time a node's status changes, the daemon logs one line: the node, its old and new status, and the problems that appeared or cleared. A red or yellow that came and went can be explained afterwards.

What the four become:
- **Status and health:** the tree, judged by the daemon. Health is a node's worst severity.
- **Doctor:** the same list of problems, after running every gatherer now, so doctor and the dot always agree.
- **Setup:** the open problems marked `setup`. The done steps shown with a ✓ go away.
- **Notifications:** a thing whose status turns red, or is well again, gets a notification. A thing is identified by its name (plus its core, for a remote's).

Decided since:
- Pausing a stream turns the automations on it red: they depend on it.

Decided by default (say if any is wrong):
- A paused automation passes nothing up: its dependencies' problems don't reach the top through it.
- A broken thing nothing uses affects nothing, so it isn't reported.
- A prompt with no declared outcome becomes an `attention` problem on its automation.
- "No automations installed yet" becomes an `attention` setup problem on the app, offering the templates.
- An untrusted automation that's on is `error` and `setup`. The top line may still sum up setup problems as one "Finish setup (N)", but that's only wording.
- The tree is worked out by the daemon alone (see above).

## Plan

This is a multi-phase plan: too much for one context to hold. It gets its own feature branch, `problems`, with a subagent and a branch per phase, merged into the feature branch, and one review before `main`. The core phases (1–4) touch no frontend code. Phases 5 and 6 do, so they start after `frontends-decomplexify` has merged, to avoid conflicts. The items in that plan's "waits on the conditions decision" list are done in phase 6.

| # | Phase | Depends on | What it removes |
|---|---|---|---|
| 1 | **The model.** The problem blueprint, each thing producing its own problems, and the tree worked out by one pure function over the facts. Readiness keeps only "can it run" and takes its problems from the tree. Decisions recorded in Technical Decisions. *Merged:* `problem.Problem` (`On`, `What`, `Fix`, `Severity`, `Setup`) and `problem.Node`; `App.Tree` grows the tree, `Readiness` is a hook's branch of it. The tree reads facts through `App` rather than a facts struct, and leaves out the slow checks (MCP connection) for phase 4. A stream failing or waiting for its app no longer stops its hooks listening. Status, doctor and setup still read `Readiness` as before, with each problem naming its own thing. | | `problem.By`, `Spoken`'s grammar, the `self`/`untrusted`/`onlyTrust` flags in `Readiness` |
| 2a | **Status from the tree.** `run-status.json` becomes the tree's snapshot, written in one place; the `--json` shape and contracts change, and frontends read the new shape with as little change as possible. *Merged:* what happens (runs, gaps, catch-up, health resets, the scheduler's problem, remotes) is written to `run-facts.json` by writers that only record; `App.WriteStatus` alone writes `run-status.json` (schema 4) from the tree, worded as it's written, after each of them, each pass and each command that changes something. Each problem is one reason with its fix as its detail; `setup` counts the setup ones. A migration moves the facts out of an old status once. Plan usage's limit waits for phase 4's gatherer. | 1 | `assess`, `whyUnhealthy`, `entryState`, `turnOnOnly`, `TurnOn`, the stream grouping, `SetupLeft`, `Status.Problem`, the `Text`/`Says` pairs, ten of the eleven writers |
| 2b | **One interface over one graph, with no facts.** Every node implements `Node`: `Problems()` and `Below()` take nothing, and each node is built holding its own definition and state. A run's outcome is its automation's state, so run problems are the automation's own. Status, trust, resolving and dependents are walks over one graph. *Merged:* each dependency kind reads a state value that judges itself (`read` → `unmet`, `problems`); an automation node holds its checks, its dependencies and its last run and gaps; the app node its own state; one walk (`problemsBelow`) serves status, readiness and catch-up. Writers below the status tree call `statusChanged`, wired to `WriteStatus`, which also clears the concept cycles 2a had left. | 2a | `Facts`, the per-kind cases in `Tree`, the second traversal of the dependency edges |
| 3 | **Notifications from status changes**, per thing, and a scheduler log line for every status change (the node, old and new status, problems appeared and cleared). *Merged:* writing run status compares each node's status with `statuses.json` (replacing `red.json`, deleted by a migration) under its lock; held is the node's (`held()`); the log lines wait in the file for the scheduler's pass, so a command's changes are logged too; the reopen-failed notification is now its app's node turning red. | 2 | `Red`, the `red` file's keys, `notifyTurnedRed`'s comparisons |
| 4 | **The daemon owns state.** Gatherers write gathered state onto nodes in the daemon's memory; the daemon alone builds and judges the graph; `status`, `doctor` and `setup` ask it through the serve protocol, `doctor` after running every gatherer now; commands that change something tell it; it gathers once before its first judgement; commands say so when it isn't running. Doctor becomes the tree's problems. | 2b | the inline slow checks, `Finding`, its ten kinds, `lastRunFinding`, `remoteFindings`, `run-status.json` as a file every command recomputes |
| 5 | **Setup from the tree.** Setup lists the setup problems, and the frontends' setup screens are built on them. | 2, `frontends-decomplexify` merged | `SetupStepFacts`, its ten step kinds and `State` strings, `setupwords.go`'s switch, the frontends' branching on step kinds |
| 6 | **Frontends and the relay on the tree** (in detail below): the relay reads a core's top status instead of working out health, plus the rest of the frontends plan's waiting list (the sidebar badge, what opening the app shows, the ranking). | 2–5 | the relay's own health rules, the frontends' remaining copies of them |

Phases 3 and 4 can run at the same time. Swift can't be built on Linux, so phases 2, 5 and 6 report their Swift changes as unverified.

## Phase 6 in detail: the frontends and the relay on the tree

Once phases 2–5 land, the core's status is the tree. Phase 6 removes what the frontends and the relay still work out themselves. Each item below is a rule a frontend has today and the field the core gives instead.

| # | Today, in the frontends | From the core instead | What goes |
|---|---|---|---|
| 1 | **The order of rows.** Each menu ranks rows itself (running first, then error, then attention) and caps them at 10 with "And N more…". | Status gives its automations in order of what matters most, the order being a fact about the app. Each menu shows the first ten. | `MenuRow.list`, `bounded`, `rank` |
| 2 | **Remote rows.** Rows from remotes are read again from `automations list` whenever a remote's `rowsRevision` changes, then merged with the local ones. | The app's node already has the remotes below it. Each remote's node carries its automations (from the remote's own status, through the session the core already keeps), so status gives them with the local ones, each with its core. | `readRemoteRows`, `remoteRows` and their revision checks, in both frontends |
| 3 | **A remote section's header.** Swift picks a status reason; the windows app words the raw state. | The remote's node gives its worst problem as its header, or its state words when it has none. | two different header rules |
| 4 | **Opening the app.** "Setup if anything's left, else Settings" is decided in `Lifecycle.reopenWindow` and `tray.ReopenWindow`, while `show-app` means Automations in all three frontends. | Status gives `open`, the target opening the app shows: `show-setup` while a `setup` problem is open, else `show-app`. `show-app` means the app's main window, the same everywhere. | `reopenWindow`, `ReopenWindow`, three readings of `show-app` |
| 5 | **The sidebar's "N to do".** | Phase 2a's `setup` count. Check that both frontends read only that. | any leftover use of `setupLeft` |
| 6 | **The relay's verdict.** `view()` in `relay/internal/web/pages.go` works out a core's health and words: "Its scheduler isn't running" from the hello, a summary falling back to the first reason or the health words, and a hint picked by whether a reason is about notifications or gaps. | A core's top node already says all of it: the scheduler not running is a problem on the app, the summary is the top node's worst problem, and each reason's `fix` says whether it needs a desktop. The relay keeps only what's about its own session with the core: offline, incompatible, connecting, and "last known" while away. | the relay's scheduler check, its summary fallback, `healthWords`, the hint's reason-kind test |

Already done by phase 5: the setup screens built on setup problems, and with them the frontends' branching on step kinds and the auto-step bug.

Questions to settle before phase 6 starts:
- Item 2 makes `status --watch` carry every remote's automations, so each change on any remote is a new status line on every desktop. Is that acceptable, or should remote automations stay a separate, revision-driven read?
- Item 6: the relay shares only the wire and `core/serve`'s client with the core (Technical Decisions). Everything above reads fields the core already sends, so that decision holds. Confirm the relay may drop its own words for the scheduler's state.
