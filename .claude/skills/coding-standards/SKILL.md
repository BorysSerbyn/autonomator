---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the layer boundaries (the UI depends only on the CLI; the edge holds only views and their words; the CLI holds no engine logic; the daemon alone holds state and judges, a fact lives in memory, a log in an archive and a person's file on disk, the app is its graph, only the loop writes, a node, a hook and an installation are three things, nodes judge only what they own, every hook the app owns belongs to a sensor, a controller, an actuator or a reporter, remotes only through their protocol; a plugin is a section of the config file and none is defined in code; the MCP server is the core's). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/autonomator, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
---

# Coding standards

## Values

**1. Complexity is the enemy.** Complexity is the length of the explanation: everything a reader must hold to predict what the code does — every type, case, condition, flag and exception. It is not how hard the ideas are. A clever design that captures the problem whole is complicated but not complex, and welcome when it makes that explanation shorter. A pile of simple types, flags and special cases is easy line by line and complex as a whole. The same behaviour can almost always be explained with much less; you just have to be creative. Lines and type counts are symptoms, not the measure.

**2. Tests aren't free.** Fewer is better; weigh each one, and ask for a test only when it's worth the weight it adds to every later change. Tests check behaviour, never structure: what a command prints, what lands on disk, what runs and when, through a package's public surface. A test that blocks a refactor without guarding behaviour gets rewritten or deleted.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Names and structure say what code does; a reason that shapes the app goes in `docs/Spec/Technical Decisions.md`, a behaviour the app promises goes in the requirements, and any other reason goes in the commit message. Only compiler and tool directives stay, and text that is data (YAML, Dotprompt templates, docs, generated contracts, the installer's header that `install.sh --help` prints); contract descriptions are `desc` struct tags.

## Terms

- **The floor** is the Kolmogorov complexity of the behaviour: the length of the shortest possible explanation of what it does. It belongs to the problem, not to our code, and only changing the requirements lowers it.
- **Complexity** is everything above the floor. It lives in one of two places, each with its own cure; find out which before fixing it:
  - **In the model**, the concepts we think in and how they relate. A wrong model makes every explanation long however clean the code is, and only rethinking the problem fixes it.
  - **In the implementation**, code longer than the model needs: duplication, parallel shapes, leftover wrappers. Routine cleanup fixes it.
- **Complicated** means hard to grasp, which is not complex. A design close to the floor may ask more of the reader per sentence; that's fine.
- **Complected** (Rich Hickey's word): braided together so the parts can't be understood apart. It's what makes complicated code bad, and how complexity gets in.

## Architecture boundaries

**1. Frontends depend only on the CLI.** autonomator-ui, autonomator-tray and autonomator-windows act only by running `autono` commands, and show what they print as is (`status --watch`, `notifications list --pending --json`). They read no core files, know no paths, compute nothing (health, schedules, times, the order of rows) and hard-code no setting keys; their one judgement is that a missing or expired (`validUntil`) status is red. Need something new? Add a `--json` command or field in Go, then display it.

**2. The core doesn't know who calls it.** The CLI is the API (`contracts/`; when a `--json` shape changes, `make contracts`, which the Swift types and the frontends' clients are generated from). No caller-specific branches, wording or colours.

**3. The CLI holds no engine logic, and no state.** `core/internal/cli` parses arguments, asks the engine, prints (`emit`, `--json`) and prompts; it imports other packages only for vocabulary and contract types. If the daemon, the MCP server or a frontend would need the same answer, it lives in the engine: never two copies of a rule, never a callback into the CLI. Model backends sit behind `llm.Backend` (one package each, chosen by `llm/registry`, never branched on by name); `internal/mcp` knows nothing of plugins, secrets, the engine or the CLI; plugins are `internal/plugins`, sign-ins `engine/internal/signin`. Exceptions on purpose: Claude Code's status line, which is Claude Code's own and not something a backend can do, and the api backend's settings, which only it has to ask for.

**4. The daemon alone holds state and judges.** State is one of three sorts, and each has one home:

- **A fact** is how things are now: trust, a pause, a sign-in that works. Its truth is in memory, on the node it describes. `state.json` is a copy kept outside the state, and keeping it is automatic: an actuator, woken by any change to the state, writes the whole file from the facts as they stand, at most once a second and once more at a clean stop, and the daemon reads it once as it starts. Nothing else reads or writes it, nothing reads it on demand, and while the daemon runs, deleting it changes nothing. A hard kill can lose the last moments. A fact is left out of the copy only when it can't mean anything after a restart.
- **A log** grows with every event: runs, gaps, spend, notifications, the event IDs a stream has seen. Its truth is on disk, behind an `archive.Archive`; a struct holds the handle, never the entries, and nothing keeps a copy of its own.
- **A file** is what a person wrote: an automation, a stream, an app, the config file. Its truth is on disk, read through `files.Cache`, which keeps the raw file and what was parsed from it, and drops both together when the file changes; nothing a file says is copied onto a node.

A command asks the daemon over its socket: a question for what it holds, `status` for a judgement, a change for what happened. A command never builds a graph, reads `state.json` or judges for itself; with the daemon down it says so and does nothing.

**5. The app is its graph.** Everything the daemon does is a node, or a hook, run by the one dispatcher: no goroutine, ticker, watcher or loop of its own beside it. Work that repeats is a hook on the clock; work that waits on the outside is a hook on a stream. So anything that can fail fails on a node and shows in the status tree, and anything that runs shows in its hook's runs. There is one graph, and it holds the methods that find and walk its nodes: no read-only copy, and no second type to read it through. Only what carries the graph sits outside it: the loop, the dispatcher, the stream runner, the socket, the archive and the file cache, and the loop of a daemon that refuses newer data and so has no graph.

**6. A node judges only what it owns.** `Verdict()` takes nothing and reads only its node's own facts and what its file says, so it can't write, make a slow call or reach beyond its file. A verdict is its problems (`statustree.Verdict`), and every node gives one: the compiler refuses a node without it. A node with runs, an automation, also gives its activity (`statustree.Activity`): whether it's off and whether it's idling. No other node has one, so only what has runs can be off or busy. It never reads another node, not even one directly below it. What takes two nodes to judge, the walk combines: a node below offers what it knows (`statustree.Offerer`), and the node above is handed what those directly below it offer and judges from that and its own file (`statustree.Combiner`). A node never works out its own status: one recursion combines each node's verdict with the statuses below it (`engine/internal/statustree`), and `Below` is the dependency edge, so status, trust, resolving a run and dependents are walks over one graph, each keeping its own rules. A problem has no kind; a field on it is allowed only if every consumer can handle it without knowing which problem it's looking at. Nothing stores or clears a problem or a verdict: the judge works them out each time it's asked.

**7. Only the loop writes.** An action changes nothing itself. It builds its changes (`Mutation`s and `Notification`s) and submits them to the loop; the loop applies them one at a time, under one lock, and `submit` returns once they're applied, or with why they were refused. Four things may submit: a component, an automation's hook, the dispatcher as it lets a run through, and the socket for a person's command. An action may submit at any moment of its run, and returns only whether it worked.

- **Once `submit` returns, any read sees the change:** a fact, a log's entry or what a file says. An action holds no copy of the graph, so nothing needs refreshing.
- **A mutation describes the change, not the result:** "add this", never "the list is now these". An action's reads aren't part of its commit, so the loop applies each mutation to the state as it stands. A sensor's reading is the exception: the newest wins.
- **Writing one of the app's own files is a mutation like any other.** The action hands over the typed definition and never sees a file or its bytes; the loop calls the thing's `Define`, and the thing serializes it, keeping what a person wrote.
- **Every mutation changes the state.** One that changes nothing is a bug.
- **The loop alone says the state changed.** It is the one source of the app's stream `state changes`: each node a mutation changed is one event, named by the node's key. Nothing else announces a change, and a person's automation can't hear this stream.
- **Applying a mutation never submits one,** and bulk bytes stay out of the loop: a transcript or a folder is written first, and the loop only moves it into place and records it.

A fact is plain data, swapped whole; whatever is worked out from it belongs in `Verdict()`, never in the state.

**8. A node, a hook and an installation are three things.** A **node** is a thing in the graph: `Key()`, `Name()`, `Verdict()` and `Below()`. It has no kind; how it's drawn is the edge's, from its key and whether a file of mine defines it (`userDefined`). A **hook** is only what runs: a name, the stream and event it hears, an action, and the handle on its runs (`engine.Hook`). It's never a node, and it holds no state of its own. An **installation** is only how a thing got here: where its file is, and whether it's trusted (`Installed`).

Two sorts of node come with more, and they mirror each other:

- **An `AppComponent`** owns what it is, written in code: one hook and its kind's `Flow` (rule 9).
- **A `UserDefined`** gives what its file says through one method of its own, parsed on each ask and never held: an automation gives a hook, an installed stream gives a stream, an external app gives its definition. It takes it back the same way, typed, through `Define`. Its parser and its writer sit beside its type, in its own package (`automations`, `streams`, `apps`). Trusting, deleting, settings and noticing a changed file work on `UserDefined`, never a branch on a kind.

No thing owns a hook: an automation gives one, and every other hook belongs to a component. A plugin is a node and not a `UserDefined`: it has no file of its own and no trust, and what it is comes from the config file on each ask.

The thing itself (`streams.Stream`, `programs.Program`, `prompts.Prompt`) doesn't know whether it's installed; a built-in one is the same type with no file, and nothing can pause, delete, edit, trust or set it. A hook hears any stream, installed or built in, and a new source of events is a stream.

**9. Every hook the app owns belongs to a component: a sensor, a controller, an actuator or a reporter.** A component is a node that owns one hook. State here means the app's own state, all three sorts of it (rule 4): a fact in memory, a log behind its archive, a person's file read through the cache. Everything else is the outside: other programs and their files, the copy of the facts in `state.json`, and what the app writes only for people, its log, reports and session folders. Every component may read the state. What sets the four apart is what else it reads and where it writes:

| Component | Reads | Writes | Never |
|---|---|---|---|
| Sensor | the outside, plus the state to know what to check | the state | changes the outside |
| Controller | the state | the state | touches the outside |
| Actuator | the state | the outside, to make it match the state | writes the state |
| Reporter | the status | tells: notices and log lines | writes the state or changes the outside |

- **The table is written once, as `Flow`.** The four kinds are four `Flow` values: what a kind takes in (the outside, state, the status) and how it puts out (to the outside and to the state: directly, indirectly or not at all). Every action is one function type, `Action`; no kind has a type of its own.
- **The loop holds every submission to its component's `Flow`.** Mutations pass only from a kind that writes the state directly (a sensor, a controller), notifications only from one that writes it indirectly (a reporter), and an actuator submits nothing. A submission that breaks the table is refused at the line that made it, and the run fails.
- **An automation's hook has no `Flow`.** It may submit only changes to its own run's entry, and notifications; a prompt or a program is never given the graph.
- **That a hook ran is the loop's bookkeeping.** A run that's let through gets its entry then, and its action changes that entry as it goes. Any other run gets an entry when it ends, and only if it submitted something or failed.
- **Nothing reports its own deeds.** What looks like a record of a deed is either a decision made before the act, which is a controller's, or the result in the world, which a sensor reads. A request to act (asking for a permission) is a change to the state, which wakes the actuator that acts on it; it is never a hook handed an action.
- **Bad news is a fact on the thing.** Whatever a sensor finds out goes on the node it describes. A component's own run fails only when it couldn't do its job.
- **A sensor never reads something only the app writes.** That fact stays in the state, and an actuator alone keeps the outside in line. A sensor and an actuator on the same outside thing are for what something else can change. The app's own write to one of its files doesn't come back as a change: the cache already holds it.
- **A trigger is one of a component's reads.** What wakes a component is something it takes in, so it may be woken only by what its row lets it read: a sensor by the outside or the state, a controller and an actuator by the state, a reporter by the status. The clock is part of the state. A change to the state wakes a component through the stream `state changes`, with its node as the event. A component that reads nothing outside is a controller, whatever wakes it: pruning runs on the clock and is one. An actuator never writes the state, so what it does can't wake it again. To an actuator the event is only a wake-up: it reads the state as it stands and makes the outside match, so a missed or merged event loses nothing. Work that only time can unblock is retried by its own action, which asks to be run again when it fails; it gets no second component on the clock. Nothing a reporter does changes what `status` shows. A loop is bounded: a change that changes nothing wakes nothing, and the dispatcher caps each hook's rate.

The loop holds what each kind may submit. A lint rule (`make loopwrites`) holds that nothing but the loop writes a node, and that an action reaches the loop only through its `submit`. A component's trigger is checked against its `Flow` as the graph is built, and one its kind doesn't read is refused. What an action reads, and whether it touches the outside, are written in its `Flow` and not checked by a tool: review holds that only sensors and actuators touch the outside, that a sensor only reads it, that an actuator only changes it, and that nothing but the app writes what has no sensor.

**10. A remote is reached only through its protocol.** As a command reaches its own daemon: what it publishes, followed through its session (the app's stream `follow <remote>`, heard by the sensor `reach <remote>`); a question, answered by the remote, shown and not kept; a state change, sent for the remote to apply. No copy of a remote's state is kept, and a remote's definitions change only on that machine. The protocol serves only what a frontend or the relay sends.

**11. Events and occurrences are one model, `internal/occurrence`,** and all schedule arithmetic lives there. The clock is a stream like any other, and its event is a schedule; the state's changes are a stream too, and its event is the node that changed; `engine/internal/clock` turns schedules into occurrences and knows nothing of the engine. A trigger is only a stream and an event, and a hook hears one: work that hears two sources is two components sharing one action. One `dispatch.Dispatcher` runs every hook, and every run, by hand included, goes through it; stopping a run and letting one through (trust, pauses, the rate cap, staleness) are the dispatcher's.

**12. No cycles between concepts inside a package.** `concepts.txt` (in `engine` and `cli`) gives every non-test file one concept; `make coupling` reports cycles and never fails. A cycle means a boundary is in the wrong place: don't move a function or add an allow-list entry to silence it. Ask whether a concept should be its own package (one sentence without "and", little from its siblings, a small surface, testable alone), whether two concepts are one, or whether shared vocabulary belongs in a leaf package; fix the design, then `concepts.txt`. `wiring.go` alone lists the stores, state changes and questions, orders what runs after a run and what a deletion forgets.

**13. The edge is views only.** `core/internal/edge/*` holds what the frontends draw from, the words everything is said in, every command offered, schedules in words, and the startup wiring. Reading and writing a person's file is not the edge's: each kind's parser and writer sit beside its type (rule 8). The rest of the core never imports the edge, and knows no wording.

**14. One thing, one view, no parallel shapes.** A dependency is the thing itself, never a wrapper; a dependent holds one flat list of them, each with `off`. No kind enums or type checks: each thing has one `View` and answers its own questions.

**15. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and is a problem on the app. Steps are never reordered or removed, and only released layouts are migrated from.

**16. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for other OSes; `internal/osboundary`'s test enforces it, and `core/` must cross-compile for Linux and Windows.

**17. A plugin is a section of the config file; none is defined in code.** A plugin is an MCP server a person adds: its command or URL, its account and the permissions it needs. Nothing in the core names one, and the app's own features never go through one. `notify_me` is the app's own tool, one entry in the engine's list of them, handed to a prompt's run: the list says what each is called, what the model is told, the permission it needs and what calling it does, and nothing else names a tool. Each of the app's own tools is a node, below what uses it: `notify_me` is the tool node that keeps the notices, with the notifications permission below it. A prompt that lists it, and the reporter that tells of status changes while failure notifications are on, have it below them; programs and the other reporters file into it without depending on it. What waits for me to acknowledge is a fact on the node that asked.

**18. The MCP server is the core's, not a plugin.** `mcp serve` is the CLI's commands as tools.

**19. Only `core/autonomator` and `core/serve` are public.** `core/autonomator` is what an app built on the engine starts from; `core/serve` is the client for the serve protocol, and imports only the standard library. Keep them small and change them deliberately. A package only one other uses goes in that one's `internal/`. Nothing app-specific is a literal: names come from `autonomator.App`.
