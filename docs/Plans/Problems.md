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

**The graph is live objects in the daemon.** The daemon keeps one object per thing: the app (the root), each automation, stream, plugin, sign-in, permission and external app, each remote, and each hook file that won't parse. The object is the node: there's no graph built beside the objects and no wrapper around them. A sign-in used by five automations is one object, and an edge is a pointer to it.

**Each object holds three things:**
- its **definition**, what I wrote: an automation's file, a plugin's config, which account a sign-in is for;
- its **state**, the physical reality of that thing right now: signed in or not, a permission granted, a server reachable, an automation's last run, gaps and trust approval, a gatherer's last error. State is plain data, a struct per kind with no methods. Kinds share no state interface, since a sign-in's reality and a permission's have nothing in common;
- its **edges**, pointers to what it depends on.

**Every object implements one interface, and judges only what it owns:**

```go
type Node interface {
    Name() string
    Target() runstatus.Target  // where clicking it takes me
    Problems() []problem.Problem
    Below() []Node
}
```

```go
type SignIn struct {
    name  string                       // definition
    state atomic.Pointer[SignInState]  // state, swapped whole by its gatherer
}

func (s *SignIn) Problems() []problem.Problem { /* reads s.name and s.state, nothing else */ }
func (s *SignIn) Below() []Node              { return nil }
```

- **`Problems` reads only the object's own definition and state.** It takes nothing, holds no app, and can't write or make a slow call: everything it could look at is already on the object. A run's outcome is its automation's state, so a failed run is one of the automation's own problems. A notification waiting is the app's state, and a remote's reasons are the remote's: facts about a node, not nodes. A thing is a node if it can be broken on its own and something can depend on it.
- **A node judges itself; the walk combines.** Status is one function, `StatusOf(n Node)`: the worst severity over a node and everything below it. No node works out its own status, so the rule (and its exceptions) is written once and no two nodes can disagree on what red means.
- **`Below` is only what's directly below a node,** never its whole subtree. Reaching the bottom is one recursive walk, the same one that works out status and "why is it red". It visits a node shared by many paths once.
- **The dependency graph and the tree are one graph.** `Below` is the dependency edge. Only the app and the remotes aren't dependencies, and the app's `Below` is the automations that are on and the remotes. Gatherers are nodes below the app, each judging its own hook's runs (phase 7; until then the app judged them). Everything that follows edges is a walk over this one graph: status, trust (what turning on would also trust), resolving a run (what must be ready first), and dependents (the same edges reversed). A walk's own rules stay in the walk: status stops below an unmet thing and leaves paused automations out, while trust and resolving see the whole graph. What only resolving needs (holding a stream closed while a run goes, trusting, describing itself) stays on `Dependency`; "unmet" goes if it's always just "has an error problem".
- **A node doesn't say who a problem is on.** The walk sets `On` to the node it asked.

**Gatherers and state changes are the only writers of state, and both write only inside the daemon.** A gatherer writes what's found out (a sign-in, a permission, a server). A state change writes what happens: a run ends, I trust something, I acknowledge a notification. ("Action" is kept for what a hook does, a prompt or a program.) Every state change implements one interface, and the daemon applies them one at a time:

```go
type StateChange interface {
    Apply(g *Graph) error  // writes onto the objects it changes
}
```

A state change writes straight onto its objects' state, and the daemon also saves what must survive a restart (runs, gaps, trust, acknowledgements) to disk, which the installations gatherer loads back on start. Definitions are different: they're what I wrote, so they stay files, and a command that changes one (adding or editing an automation) writes the file and tells the daemon, whose installations gatherer reloads it.

| Gatherer | Writes onto | What |
|---|---|---|
| installations | the app | which objects exist, their definitions and edges, and their history from disk (runs, gaps, trust, acknowledgements) |
| sign-ins | each sign-in | signed in or not |
| permissions | each permission | granted or not |
| MCP servers | each plugin | reachable, its tools |
| `reach <remote>`, a hook on the remote's session (a stream the app ships) | each remote | its connection and the latest publication as received |
| backend, Claude Code, plan usage | the app | their readings |

```go
type Gatherer interface {
    Name() string
    Every() time.Duration        // how often it's due; installations has none and runs on change
    Gather(ctx context.Context)  // writes what it finds onto the objects it covers
}
```

- **The app defines every gatherer.** Users never define one, and installing something never starts one. Each run, a gatherer goes through the objects of its kind, checks them side by side, and writes each one's state. Errors are per object, so one server that can't be reached doesn't blind the rest.
- **The installations gatherer runs first, and on change.** On start, and whenever a command says it changed something. It keeps the existing object for each name that's still there, so editing an automation never loses a sign-in's state; new objects start "not checked yet" and their gatherers check them now. A file that won't parse becomes a broken-hook object with its error.
- **Saving state is one mechanism, in phase 4c.** Reading and writing a node's state to disk isn't special to the nodes that need it: state is plain data, so it serializes the same way whatever it is, and runs share the machinery every other node uses. The daemon saves every node's state by its name, gathered state included, in one file (`state.json`: a node's name to its state), written whole through `atomicfile` and loaded back on start, so a restart starts from the last known values. Generics carry the typing (`Save[T]`, `Load[T]`), so no kind has code of its own for it. The daemon is the only writer, so it needs no lock. Run history keeps only the newest runs per automation. One migration moves the existing files (run facts, trust, acknowledgements) into it, once.
- **Gatherers share the clock, not the hook interface, for now.** The daemon schedules them with the same clock and dispatcher as automations. Borys's view is that a gatherer is a hook, and that today's hook is bloated: it bundles what something scheduled is (a trigger and an action) with what an installation carries (a file, trust, settings, lists, history). Slimming the hook so a gatherer can be one is left for after this plan. Phase 4 leaves room for it: gatherers are scheduled through exactly the path automations are, with no scheduler of their own, and nothing outside the daemon's wiring depends on a gatherer not being a hook.
- **"Couldn't ask" isn't "the answer is bad".** Each gatherer decides which of its errors mean it couldn't find out (the `claude` CLI crashed, a probe timed out) and which are the answer (a server that's down, a permission denied). A bad answer is the object's state, and a problem on it. Couldn't ask leaves the object's state as it was, and the gatherer writes the error onto itself: an `attention` problem ("can't check X"), gone as soon as it succeeds again.
- **State is swapped whole.** A gatherer stores a new state value with one atomic swap while the walk reads, so no node needs a lock. One judgement may see a sign-in from one second and a plugin from the next; each is true, and the next judgement catches up.

**Storage is touched at known moments; everything else is memory.** The program talks to itself through memory: objects hold their state, and nodes, the judge, gatherers and state changes read and write only objects. Disk is touched at exactly two moments: on start, saved state is loaded onto the objects; after a state change, the changed state is saved. `state.json` is the saved copy of the objects' state, keyed by node name, never something a judgement reads.

**The judge is a function, not a list.** Nothing stores problems or verdicts. Refreshing state belongs to gatherers and state changes; the judge only computes, from the state the objects hold right now, whenever it's asked:

```go
func Judge(n Node) Verdict  // the worst severity over n and below it, and the problems that make it so
```

- **Every answer is judged on the spot.** A question (the status, the automations list, a `show`, "is standup ready to run?") is answered by calling the judge then, so a verdict is never stale and there's no cache to keep in step. Judging is a walk over objects in memory, so it costs next to nothing.
- **What's remembered is only each node's last verdict, for telling changes.** After every write to state (a gatherer's or a state change's), the daemon judges the top node and compares it with the last verdict it told. A node whose verdict changed gets its notification, its log line and a push to `status --watch`, all from that one step. That last verdict is the notifier's own state, saved like any other.

**Only the daemon judges, and commands only ask it.**
- **The daemon listens on a local Unix socket,** in the user's data folder and open only to that user, speaking the serve protocol (`autono serve`, as remotes and the relay already use). Unix sockets work on Windows 10 and later too, so it's one mechanism on every OS. Nothing goes through files: no status file to watch, no wake file.
- **A command asks its actual question and gets the finished answer.** It holds no graph and no state of its own, so it has nothing to judge with. The lists, `show`, review, setup and `run`'s readiness check are answered by the daemon like `status` is.
- **Every command that needs a judgement or changes state asks the daemon:** `status`, `doctor`, `setup`, `run`, `trust`, acknowledging, review and `automations check`. `status --watch` relays the daemon's events.
- **No command judges for itself.** If the daemon isn't running or doesn't answer, the command says so and how to start it, and does nothing else: no throwaway graph, no gathering of its own. That's `doctor`'s diagnosis then. A failed run started by hand while the scheduler is stopped isn't possible, so nothing goes untold.
- `doctor`, and setup's check, ask the daemon to run every gatherer now, wait, then ask for the tree.
- After a command changes a definition or signs in, it tells the daemon, which runs the gatherers it affects. A state change sent to the daemon is applied at once, so the next answer already reflects it, with no waiting for a pass.
- On start, the daemon runs the installations gatherer, then every other gatherer once, before its first judgement, so a restart never shows a wrong status, only a short "checking".

What the four become:
- **Status and health:** the tree, judged by the daemon. Health is a node's worst severity.
- **Doctor:** the same list of problems, after running every gatherer now, so doctor and the dot always agree.
- **Setup:** the open problems marked `setup`. The done steps shown with a ✓ go away.
- **Notifications:** a thing whose status turns red, or is well again, gets a notification. A thing is identified by its name (plus its core, for a remote's).

Decided since:
- Pausing a stream turns the automations on it red: they depend on it.
- No automations installed is no problem: an empty app isn't broken, and its status is `none` (grey).

Decided by default (say if any is wrong):
- A paused automation passes nothing up: its dependencies' problems don't reach the top through it.
- A broken thing nothing uses affects nothing, so it isn't reported.
- A prompt with no declared outcome becomes an `attention` problem on its automation.
- An untrusted automation that's on, or never started, is `error` and `setup`. The top line may still sum up setup problems as one "Finish setup (N)", but that's only wording.
- The tree is worked out by the daemon alone (see above).

## Plan

This is a multi-phase plan: too much for one context to hold. It gets its own feature branch, `problems`, with a subagent and a branch per phase, merged into the feature branch, and one review before `main`. The core phases (1–4) touch no frontend code. Phases 5 and 6 do, so they start after `frontends-decomplexify` has merged, to avoid conflicts. The items in that plan's "waits on the conditions decision" list are done in phase 6.

| # | Phase | Depends on | What it removes |
|---|---|---|---|
| 1 | **The model.** The problem blueprint, each thing producing its own problems, and the tree worked out by one pure function over the facts. Readiness keeps only "can it run" and takes its problems from the tree. Decisions recorded in Technical Decisions. *Merged:* `problem.Problem` (`On`, `What`, `Fix`, `Severity`, `Setup`) and `problem.Node`; `App.Tree` grows the tree, `Readiness` is a hook's branch of it. The tree reads facts through `App` rather than a facts struct, and leaves out the slow checks (MCP connection) for phase 4. A stream failing or waiting for its app no longer stops its hooks listening. Status, doctor and setup still read `Readiness` as before, with each problem naming its own thing. | | `problem.By`, `Spoken`'s grammar, the `self`/`untrusted`/`onlyTrust` flags in `Readiness` |
| 2a | **Status from the tree.** `run-status.json` becomes the tree's snapshot, written in one place; the `--json` shape and contracts change, and frontends read the new shape with as little change as possible. *Merged:* what happens (runs, gaps, catch-up, health resets, the scheduler's problem, remotes) is written to `run-facts.json` by writers that only record; `App.WriteStatus` alone writes `run-status.json` (schema 4) from the tree, worded as it's written, after each of them, each pass and each command that changes something. Each problem is one reason with its fix as its detail; `setup` counts the setup ones. A migration moves the facts out of an old status once. Plan usage's limit waits for phase 4's gatherer. | 1 | `assess`, `whyUnhealthy`, `entryState`, `turnOnOnly`, `TurnOn`, the stream grouping, `SetupLeft`, `Status.Problem`, the `Text`/`Says` pairs, ten of the eleven writers |
| 2b | **One interface over one graph, with no facts.** Every node implements `Node`: `Problems()` and `Below()` take nothing, and each node is built holding its own definition and state. A run's outcome is its automation's state, so run problems are the automation's own. Status, trust, resolving and dependents are walks over one graph. *Merged:* each dependency kind reads a state value that judges itself (`read` → `unmet`, `problems`); an automation node holds its checks, its dependencies and its last run and gaps; the app node its own state; one walk (`problemsBelow`) serves status, readiness and catch-up. Writers below the status tree call `statusChanged`, wired to `WriteStatus`, which also clears the concept cycles 2a had left. | 2a | `Facts`, the per-kind cases in `Tree`, the second traversal of the dependency edges |
| 3 | **Notifications from status changes**, per thing, and a scheduler log line for every status change (the node, old and new status, problems appeared and cleared). *Merged:* writing run status compares each node's status with `statuses.json` (replacing `red.json`, deleted by a migration) under its lock; held is the node's (`held()`); the log lines wait in the file for the scheduler's pass, so a command's changes are logged too; the reopen-failed notification is now its app's node turning red. | 2 | `Red`, the `red` file's keys, `notifyTurnedRed`'s comparisons |
| 4 | **The daemon owns the graph.** The nodes become live objects in the daemon, each holding its definition, its state (plain data) and pointers to what it depends on; `Problems()` reads only those. Gatherers, the installations gatherer first, are the only writers of state, with the scheduler writing runs; `status`, `doctor` and `setup` ask the daemon through the serve protocol, `doctor` after running every gatherer now; commands that change something tell it; it gathers once before its first judgement. Doctor becomes the tree's problems. *4a merged:* each kind is its own object (definition, state behind an atomic pointer, edges); `read`, the `state` interface, `dependencyNode`, `waitingNote`, `remoteReason` and the grower went; unmet is the first problem that `Blocks`, and a problem may say what it `Opens`. Objects are still built per judgement; 4b keeps them in the daemon and adds the gatherers, 4c the serve requests. *4b1 merged:* the daemon keeps one graph across its passes: each judgement reloads it with the pass's app, keeps the object (and the automation) for each name still reached, gathers it again and forgets the rest. The daemon now judges with the app it reloaded for the pass, so a sign-in made after it started is seen. *4b2 merged:* gatherers (`sign-ins`, `permissions`) are scheduled on the routines' clock and dispatcher, each due every minute, and the wake file starts every one; a thing new to the graph is checked as it's added, so the first judgement has every reading; one that couldn't be asked about keeps its reading and is an `attention` problem on its gatherer, which is below the app. While the daemon runs, only it writes run status: a command that changes something only wakes it, and status changed in the daemon makes a pass. *4b3 merged:* the slow checks are gatherers: `MCP servers` (each plugin reachable, on the plugin), `backend` and `plan usage` (on the app, which is kept in the graph too); over the usage limit is an `attention` problem on the app. A gatherer that doesn't own its things' whole state (MCP servers, the app's) is started after the pass that added one, so its readings come a moment after the first judgement. *4b4 merged:* `doctor` lists run status's reasons, the tree's problems, so it and the dot agree; `Finding`, its kinds, `lastRunFinding`, `remoteFindings` and asking a remote for its doctor went, and a remote's node took the words doctor had for it (its problem, the destination, the SSH agent). `Readiness.Check` stays only for `automations check` until 4c. | 2b | the per-pass rebuild of nodes, `read`, the `state` interface and the wrapper nodes (`dependencyNode`, `waitingNote`, `remoteReason`), the inline slow checks, `Finding`, its ten kinds, `lastRunFinding`, `remoteFindings`, `run-status.json` as a file every command recomputes |
| 4c | **Commands ask the daemon; state changes; one saving mechanism.** 4c1: the daemon listens on a local Unix socket speaking the serve protocol, and every command that judges or changes state asks it, refusing when it isn't running; `doctor` asks it to gather everything first. 4c2: running, trusting and acknowledging become `StateChange`s the daemon applies one at a time, and the daemon saves every node's state through one mechanism into `state.json`, with one migration from the old files. *4c1 merged:* the daemon listens on `daemon.sock` in the data folder (a temp-folder name when that path is too long for a socket) and keeps run status in memory; `status`, `status --watch`, `doctor` and `serve` sessions ask it, a command that changed something asks it for a pass and waits for it, and without it they say only that it isn't running. `run-status.json`, the heartbeat written to it and the wake file went (a migration removes them). The list, show, review and setup commands still build their own graph for their views: that's 4c2's or a phase of its own. *4c2a merged:* `state.json` holds each automation's runs (`runs:<name>`) and each installation's trust (`trust:<name>`) through `atomicfile.Load[T]`/`Save[T]`, and one migration moved `run-facts.json` and `trust.json` into it. Running and trusting are `StateChange`s (`Apply(a *App)`: the state lives in the file, read by each judgement, not on the objects) that only the daemon applies, a command's over the socket (`apply`), each judged at once; `status` and `changed` are judged when asked, so `judgements` and the wait after a change went. The scheduler's problem and the remotes are the daemon's, in memory. | 4b | commands building their own graph or gathering, the permission-request handler writing the OS's answer itself, commands reading the backend with the scheduler stopped, `run-facts.json`, the trust and acknowledgement files' own formats, `UpdateJSON`'s locks on them, the wake file *4c2b merged:* the app's notifications, each remote's copy and the last verdicts moved into `state.json` too (`notifications:`, `notifications:<remote>`, `statuses`), recorded, acknowledged, delivered, pruned and mirrored as state changes; `notifications` became rules over a list in memory. *4c2c's correction merged:* state lives on the objects, the scheduler keeping one for every installed thing (each store gives a name's), and `state.json` is only their saved copy, by node name, loaded on start and written whole after a change (`Apply(g *graph)`); the last verdicts are the observer's own (`lastVerdicts`), beside the graph. A command reads what the objects hold by asking (`question`: runs, trust records, notifications), so no process but the scheduler reads the file. *The installations gatherer merged:* the scheduler reads the installations on start, at each pass, on `changed` and when a change names something new, and holds that app; judging no longer loads anything, and an object is filled once per load rather than once per judgement. |
| 4d | **A minimal hook** ([[Plans/Hooks|its plan]]). A hook is a trigger, an action and its run history, and never a node; a node can own hooks (an automation has one, the app owns the gatherers); every gatherer is a plain hook. Starts by vetting how the trigger's methods divide, and reports before building on it. | 4c | the stopgaps: installations re-read every pass (a stream watching the hooks folder instead), permissions polled, gatherers recording their own errors (a failed run instead), "a gatherer isn't a hook" in the daemon's wiring and its imitation of the dispatcher |
| 5 | **Setup from the tree.** Setup lists the setup problems, and the frontends' setup screens are built on them. Decided before it started: installing templates isn't setup (only the installer and the updater offer templates); a backend not chosen yet, or chosen and broken, is a setup problem whose fix in Setup is the chooser, built from the setting rows Settings draws (`none` is a choice, not a problem); the MCP connection is a node under the app, connected by the daemon without asking, with no problem when `mcp.connect` is off; a failed reopen after holds leaves setup and stays in status and doctor. *5a merged:* the backend not chosen yet is an `attention` setup problem, "no automations installed yet" isn't a problem, and the daemon connects the MCP server (a hook of the app's on the clock), so setup has no `mcp` step. *5b merged:* `setup --json` is the setup problems (`text`, `fix`, a target, and the `actions` read from the fix's commands: a button each, a setting's row for `settings set`, the review of what needs it for a trust); both frontends' Setup screens draw only that. A routine never started (paused, never trusted) counts its own setup problems in status and setup; one paused afterwards raises nothing. Templates moved to `templates install` with no template, which the installer runs on a first install. | 2, `frontends-decomplexify` merged | `SetupStepFacts`, its ten step kinds and `State` strings, `setupwords.go`'s switch, the frontends' branching on step kinds |
| 6 | **Frontends and the relay on the tree** (in detail below): the relay reads a core's top status instead of working out health, plus the rest of the frontends plan's waiting list (the sidebar badge, what opening the app shows, the ranking). *6a–6c merged:* items 1–9. *6d merged:* a remote's session is a stream the app ships (`follow <remote>`, a hidden `autono follow`), and a plain hook its node owns (`reach <remote>`) writes what it hears onto the node; the node comes from the installations, and "can't reach X" from the hook's last run. `remoteKeeper` went. *6e merged:* item 10: the process is the daemon in every word, identifier and name the OS keeps (`<prefix>.autono.daemon`, `autono-daemon.service`, the `autono-daemon` Run value, `daemon.log`); the installer removes the old login item on update and uninstall, keeping whether it starts at login. *Phase 6 done.* | 2–5 | the relay's own health rules, the frontends' remaining copies of them |
| 7 | **Every hook belongs to a node** (in detail below): gatherers and status reactors become nodes that own a hook, like automations; `status` becomes the tree asked from any node at any detail; what the daemon's loop still does by hand becomes gatherers, a stream and hooks. *7a merged:* `status [<name>] [--detail line|problems|all]` is asked of any node, `--watch` too (a `watch` request on the daemon's socket, which sends that view on each change and a ping on a heartbeat that changes nothing); `all` adds `nodes`, each node's own verdict, problems, held, what stops it and what's directly below it, with no `validUntil`. The frontends ask as before, at `problems`. *7b merged:* each gatherer is a node below the app (`gatherer:<name>`) owning its hook, and its failed run is an `attention` problem on it; the app no longer judges them. The health reset went (`healthReset`, `HealthResetAt`, `recordDependencies`, `unmet.json`, which a migration removes, and the runner's `ClearErrors`); `streams dismiss <stream>` forgets a stream's last error, offered on its view while it has one. *7c1 merged:* the loop's chores are hooks on the clock the app's node owns, judging their runs (`prune history` hourly, `keep apps open` and `reopen held apps` every 30 seconds); `check the SSH agent` is a gatherer onto each remote's node (the `ssh-agent-problem` file went, removed with `unmet.json` by one migration, and `remotes check` asks the daemon); `read the login shell's PATH` is a gatherer the daemon also runs once before its first pass, still saving `login-path` for commands to adopt; matching installs to their templates is part of reading the installations. *7d merged:* `doctor` is `status --check` (every gatherer first, fails on an error, at any head and detail), its former name kept as a CLI alias and an MCP tool; `--local` went; `status` marks each problem ✗ or !. *7e merged:* the status reactors: `watch the status` (`status --watch --detail all --events`) and two hooks on it, `notify of status changes` and `log status changes`, each a node the app owns, remembering the last tree as its state; the judgement no longer tells (`noteChanges`, `lastVerdicts`, the `verdicts` key go). The tree says which nodes notify (`notifies`), and holds every node until each gatherer has run once since the daemon started, so a restart tells nothing (before, a red sign-in read as recovered until checked again). `watch` and `follow` write their events through one `streams.Emitter`. *Updates merged:* the gatherer `read the latest release` (hourly, a reading under 10 minutes old kept, so the commands that start every gatherer don't spend GitHub's limit) writes onto the app's node in memory, `update --check` counting too; the app's chore `install updates` acts on it. What was tried is the update's progress record, why it waits is worked out when `update status` asks the daemon, and `update-auto.json` goes (`autoUpdater`, `RecordTry`, `RecordWaiting`, `RecordCheck`). *Wakes merged:* the app's stream `watch for wakes` (`autono wakes`) prints `woke`, and the app's hook `catch up after waking` writes the wake onto the app's node, then starts every gatherer and a pass; every run waits 15 seconds after a wake, not only the clock's first pass (chosen by the orchestrator, for me to confirm). The loop is the clock and the dispatcher, except the MCP connection (7f). | 6 | `autoUpdater`, `appKeeper`, the pass's hand-made calls, `recordAgentProblem`'s and `saveLoginPath`'s files, `unmet.json` and the health reset, `lastVerdicts` as a separate observer, the app node judging its gatherers' runs |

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
| 7 | **Remote notifications.** Each remote's notifications are mirrored into a local copy (one per remote in `state.json`), with marks made locally on top: delivered as an OS notification, and acknowledged. Two places track one notification. | The remote publishes its waiting notifications with its status. Acknowledging one is a state change sent to the remote over the protocol, which the remote applies. The desktop keeps only what it alone knows: which ones it has already shown as an OS notification. | the local copies, the local acknowledgement record (`AcknowledgedOn`), the separate notification fetches |
| 8 | **Whether a remote's scheduler is alive** travels apart from its status: in the hello's `SchedulerAlive` and a `scheduler` push. | It's a problem on the remote's app node, so it arrives in the published status like any other. | `SchedulerAlive` in the hello, the `scheduler` message, the frontends' and relay's handling of it |
| 9 | **Served commands nothing sends.** A command is served by marking it, whether or not a frontend or the relay ever sends it to a remote. | Each served command is checked against what the frontends and the relay actually send; the rest stop being served. The protocol offers only what's used, and grows when something needs more. | the served marks on commands nothing sends to a remote |
| 10 | **The process is called the scheduler.** It now owns state, gathers, judges, answers commands, applies and saves state changes, tells changes and keeps remotes' sessions; scheduling runs is one part of it. "The scheduler isn't running" tells a user scheduling stopped, when nothing works. | One name for the process everywhere, **the daemon**: in the code, the docs, the protocol and the words a user sees ("the daemon isn't running"). "Scheduler" is kept for the clock and the dispatcher alone. | `scheduler` naming the whole process, `schedulerAlive` and the words built on it |

**A remote is reached only through its protocol, the way a command reaches its own daemon.** The desktop never reaches into a remote's files or state: a remote runs its own gatherers, keeps its own state and judges its own tree. There are exactly three ways in, the same three a local command has with its own daemon:
- **What it publishes**, followed through its session: its verdict, the problems its walk found, its rows and its waiting notifications. Locally, a remote's node holds its connection and this latest publication, written by one hook on the session's stream (see [[Plans/Hooks|the minimal hook]]).
- **A question**, asked when a screen needs it and answered by the remote with its own view: a remote automation's runs, a run's details. The answer is shown, not kept.
- **A state change**, sent for the remote to apply: pausing an automation, acknowledging a notification, running one now.

A remote's definitions (adding, editing or deleting an automation, templates, settings, secrets) are changed only on that machine: no served command changes them. That's not a judgement on the feature, just that nothing uses it today; the protocol offers only what's used. Besides those three ways in, the session itself is the remote node's connection state: the hello (version, protocol, OS, a read-only key) and its pings. Whether the remote's scheduler is alive isn't connection state: on the remote it's a problem on its app node, so it arrives in the published status, and the hello's `SchedulerAlive` and the `scheduler` push go. Something only the remote machine's own user can do (a sign-in in a browser, an OS permission prompt) stays the remote's problem, whose fix says where it has to be done; the desktop shows it. Check how sign-ins on a remote work today when this phase starts.

Nothing else is asked, and no copy of the remote's state is kept. Items 2, 7, 8 and 9 bring the code to that.

Already done by phase 5: the setup screens built on setup problems, and with them the frontends' branching on step kinds and the auto-step bug.

Decided before phase 6 started:
- **Item 2: remote automations come through `status --watch`.** A remote is an extension of the local core, as important as what runs here; it's only the remote's job to report its statuses. Each change on a remote is a new status line on every desktop, and that's accepted.
- **Item 6: the relay drops its own words for the scheduler's state** and shows what the core already sends. Its decision to share only the wire and `core/serve`'s client with the core holds.

## Phase 7 in detail: every hook belongs to a node

Decided with me after phase 6. A hook stays divorced from the node: it's a trigger and an action holding its run record. But every hook belongs to a node, and that node judges its own hook's runs. Three kinds of node own a hook, and all of them are in the tree:
- **An automation** does my work.
- **A gatherer** reads what's true in the world into the tree.
- **A status reactor** (`StatusReactor`) hears what changed in the tree and acts on it, outward.

This replaces "gatherers aren't nodes" (in [[Plans/Hooks|the minimal hook]]): a gatherer's failed run is a problem on the gatherer itself, as a failed run is on an automation, and the app no longer judges its gatherers' runs for them. The app's `Below` holds its own gatherers and reactors beside the automations and remotes. They're the app's own: never listed as rows and untouchable, while their problems pass up the walk like any other. A remote's node owning `reach <remote>` (6d) already has this shape.

**`status` is the tree, asked from any node at any detail.** Today's `status` is the frontends' view (rows and deduplicated reasons), a shape from phase 2a nobody revisited. It becomes the tree query:
- **a head node**, the app by default: `status homelab`, `status gmail-triage` read from that node down;
- **a level of detail:** a one-line status per node, some detail (problems and their fixes), or everything (each node's verdict, problems and unmet dependencies);
- **`--watch`** at any head and any detail.

The frontends keep asking for what they use, so nothing they don't use reaches them. Whether `doctor` is then only `status` at full detail, and folds into it, is mine to decide: report what's left of it. The same goes for views that only repeat a node's status (`automations show`'s health, a remote's header text).

**The status reactors are plain hooks on an ordinary stream:** the app ships a stream running `autono status --watch` at full detail, hidden and untouchable like its other streams. No other kind of stream, no source interface. Each reactor remembers the last tree it saw as its own node's state, saved like any state, and compares; so `lastVerdicts` goes. The reactors:
- **notifying:** a node turned red or recovered, so it records the notification;
- **logging:** a node's verdict changed, so it writes the log line.

**A reactor never changes anything `status` shows.** It acts only outward: recording a notification, writing a log line. So no reactor can hear another's action, and loops are impossible by construction. The only change a reactor makes to the tree is its own run failing or recovering on its own node, which settles by itself, since failing again isn't a change. The compiler enforces it, not review: the reactors live in a package of their own (`engine/internal/reactors`), and a reactor's action is handed only what it heard (the status as plain data, decoded from the stream's event) and an `Outward` interface (`Notify`, `Log`) the engine implements. It gets no graph, no objects and no `apply`, and a `depguard` rule forbids the package importing the engine or anything that changes state; review only has to watch `Outward`.

**The health reset goes, with nothing in its place.** Runs don't start while a dependency is unmet, so one going missing mid-run is rare; when it happens, the automation stays red until its next run or until I dismiss it. `healthReset`, `HealthResetAt`, `recordDependencies`, `unmet.json` and the streams runner's `ClearErrors` go. A stream's last error clears on its next event, or when I dismiss it.

**What the daemon's loop still does by hand, and what each becomes** (names as they'll be in the code):

| Becomes | Kind | Replaces |
|---|---|---|
| `readUpdate` | gatherer, on the clock | the check half of `autoUpdater`, its timer and in-flight flag |
| `readSSHAgent` | gatherer, on the clock | `recordAgentProblem` and the `ssh-agent-problem` file |
| `readLoginPath` | gatherer, on the clock and at start | `saveLoginPath` and its file |
| `readMCPConnection` | gatherer | the reading half of `connectMCP` |
| part of `loading` | gatherer ("read the installations") | `RecordMatchedInstalls` at startup |
| `watchingWakes` | a stream the app ships, heard by the clock's catch-up and the gatherers | `sysenv.SleptSince` and the gap check in the loop |
| `installingUpdates` | a hook acting on what `readUpdate` found | the install half of `autoUpdater`, `RecordTry`, `RecordWaiting` |
| `connectingMCP` | a hook acting on what `readMCPConnection` found | the acting half of `connectMCP` |
| `keepingAppsOpen` | a hook on the clock | `appKeeper` |
| `reopeningHeldApps` | a hook on the clock | `recoverHolds` called each pass |
| `pruningHistory` | a hook on the clock | the hourly prune in the loop |

A hook that acts belongs to the node whose state it acts on; where that's unclear, say where it went and why.

**Done when** the daemon's loop is the clock and the dispatcher: everything else it does is a hook that belongs to a node.

## Before the final merge

- **The standards and the glossary describe the model as a whole.** The architecture boundaries in the `coding-standards` skill and `docs/Glossary.md` are read through against the code and rewritten where the plan changed them (the daemon and its socket, live objects, the judge, state changes, hooks and automations, gatherers, the app's own hidden streams, remotes' three ways in), not patched line by line.
- **Every decision made with me is in the docs.** The decisions settled in conversation while this plan ran are checked one by one against Technical Decisions and the requirements, so none lives only in chat.
- **The flaky tests are fixed:** `TestGapsCommands` and `TestTurningRedNotifiesOnce`.
- **One review of the whole branch**, the `review` skill run by the main session. Its findings are weighed against my recorded decisions before they're fixed: one that would undo or contradict a decision comes to me first.
- **Then review and trim passes** for the length of the code. *The review's correctness findings merged:* a state change can't drop objects mid-judgement and only a delete forgets a name's saved state (correctness 1, 2); the daemon listens as soon as it holds its lock (3); a long data path's socket sits in a folder only I own (4); a skipped stream line is the stream's error (5); the status log names a new node only with a problem (6); 7f (`check the MCP connection` reads, the node's own hook `connect the MCP server` connects, hearing each reading), chores are nodes, `find gaps` is a gatherer, and the loop plans only after a change (7); finding 8 was withdrawn by the reviewer. The relay's grey dot reads Idle.
- **A pressure test of the app in a container**, by an agent of its own, before I test it: the app installed and run as a user would, every command and flow pushed hard (restarts, many automations, failing runs, missing dependencies, upgrades from `main`), to find regressions and bugs. What it finds is fixed on the branch.
- **Then I test the app, and it merges.**
