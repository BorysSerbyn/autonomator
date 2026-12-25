---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the layer boundaries (the UI depends only on the CLI; the edge holds only views and their words; the CLI holds no engine logic; the daemon alone holds state and judges, a fact lives in memory, a log in an archive and a person's file on disk, the app is its graph, only the loop writes, a node, a hook and an installation are three things, nodes judge only what they own, the app works by control loops and every loop closes through an actuator or a verdict, every hook the app owns is a sensor, a controller or an actuator of the thing it tends, or a reporter's, remotes only through their protocol; a plugin is a section of the config file and none is defined in code; the MCP server is the core's). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/autonomator, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
---

# Coding standards

## Values

**1. Complexity is the enemy.** Complexity is the length of the explanation: everything a reader must hold to predict what the code does — every type, case, condition, flag and exception. It is not how hard the ideas are. A clever design that captures the problem whole is complicated but not complex, and welcome when it makes that explanation shorter. A pile of simple types, flags and special cases is easy line by line and complex as a whole. The same behaviour can almost always be explained with much less; you just have to be creative. Lines and type counts are symptoms, not the measure.

**2. Tests aren't free.** Fewer is better; weigh each one, and ask for a test only when it's worth the weight it adds to every later change. Tests check behaviour, never structure: what a command prints, what lands on disk, what runs and when, through a package's public surface. A test that blocks a refactor without guarding behaviour gets rewritten or deleted.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Names and structure say what code does; a reason that shapes the app goes in `docs/Spec/Technical Decisions.md`, a behaviour the app promises goes in the requirements, and any other reason goes in the commit message. Only compiler and tool directives stay, and text that is data (YAML, Dotprompt templates, docs, generated contracts, the installer's header that `install.sh --help` prints); contract descriptions are `desc` struct tags.

**6. One model, changed one way.** The app keeps one model of itself and of what it believes about the world around it: everything it is and everything it relies on is a thing in that model, holding what the app currently knows about it. The model changes through a single writer, and each kind of work moves information in one direction only. Nothing is known that the model doesn't hold, and nothing changes that the model doesn't show, so at any moment I can say what the app believes, how it came to believe it, and what it will do. A change that keeps knowledge beside the model, or changes it some other way, is wrong however well it works. Rules 4 to 9 below are how the code holds this.

## Terms

- **The floor** is the Kolmogorov complexity of the behaviour: the length of the shortest possible explanation of what it does. It belongs to the problem, not to our code, and only changing the requirements lowers it.
- **Complexity** is everything above the floor. It lives in one of two places, each with its own cure; find out which before fixing it:
  - **In the model**, the concepts we think in and how they relate. A wrong model makes every explanation long however clean the code is, and only rethinking the problem fixes it.
  - **In the implementation**, code longer than the model needs: duplication, parallel shapes, leftover wrappers. Routine cleanup fixes it.
- **Complicated** means hard to grasp, which is not complex. A design close to the floor may ask more of the reader per sentence; that's fine.
- **Complected** (Rich Hickey's word): braided together so the parts can't be understood apart. It's what makes complicated code bad, and how complexity gets in.

## Architecture boundaries

**1. Frontends depend only on the CLI.** autonomator-ui, autonomator-tray and autonomator-windows act only by running `autono` commands, and show what they print as is. They read no core files, know no paths, compute nothing (health, schedules, times, the order of rows) and hard-code no setting keys; their one judgement is that a missing or expired (`validUntil`) status is red. Need something new? Add a `--json` command or field in Go, then display it.

**2. The core doesn't know who calls it.** The CLI is the API (`contracts/`; when a `--json` shape changes, `make contracts`, which the Swift types and the frontends' clients are generated from). No caller-specific branches, wording or colours.

**3. The CLI holds no engine logic, and no state.** `core/internal/cli` parses arguments, asks the engine, prints and prompts; it imports other packages only for vocabulary and contract types. An answer the daemon, the MCP server or a frontend would also need lives in the engine: never two copies of a rule, never a callback into the CLI. Model backends sit behind `llm.Backend`, never branched on by name; `internal/mcp` knows nothing of plugins, secrets, the engine or the CLI. Two exceptions on purpose: Claude Code's status line, and the api backend's settings.

**4. The daemon alone holds state and judges.** State is one of three sorts, each with one home. What's bounded has its truth in memory; what grows without a bound has it in storage:

- **A fact** is how things are now: trust, a pause, a sign-in that works. Its truth is in memory, on the node it describes. The copy on disk is outside the state: each installed thing has a state file, written by an actuator of its own when its facts differ from the file (at most once a second, and at a clean stop), and removed by the data folder's when the thing is gone. The daemon reads the files once, as it starts; nothing else writes them and no question is answered from them. A fact is left out of the copy when it means nothing after a restart, or when a log already says it and a start can rebuild it from there.
- **A log** grows with every event: runs, gaps, spend, notifications, what a stream gave. Its truth is on disk, behind an `archive.Archive`; a struct holds the handle, never the entries. What a log can answer is asked through an accessor on its archive, never kept as a fact beside it.
- **A file** is what a person wrote: an automation, a stream, an app, the config file. It's what they want, and its truth is on disk. The data folder only passes on what's on disk: which files are there, and a version of each (its path, size and time), never what one says. Each thing takes in its own file when its version there changes, and only then is it woken: it's read and parsed outside the loop, by its kind's parser, and the loop replaces the definition on that thing's node, whole. So many files changing are as many changes, and they show once: nothing is shown while something still waits to be taken in, and the last one taken in shows it all. A change costs what changed, not what's installed. A file that can't be read or parsed is a problem on its own thing; a folder that can't be read is a problem on the data folder, and what it held stays. Nothing else reads a person's file or keeps a second copy of what it says. A definition is a value, never edited in place, so a run keeps the one it started with.

A command asks the daemon over its socket: a question for what it holds, `status` for a judgement, a change for what happened. It never builds a graph, reads a state file or a person's file, or judges for itself; with the daemon down it says so and does nothing.

**5. The app is its graph.** Everything the daemon does is a hook, run by the one dispatcher, or a stream, run by the one stream runner: no goroutine, ticker, watcher or loop of its own beside them. Every hook and every stream belongs to a node (rule 8), so anything that can fail fails on a node and shows in the status, and anything that runs shows in its hook's runs. There is one graph, and it holds the methods that find and walk its nodes: no read-only copy, no second type to read it through. Only what carries the graph sits outside it: the loop, the dispatcher, the stream runner, the socket and the archive.

**Only the app decides what exists. Everything else reports what it holds.** A thing says what should exist because of it (`Implies`): the data folder the things its files name, the config file its plugins and remotes, a thing what it needs, and itself for as long as it still holds something of its own (trust, a run, what it was told). The app's node starts from its fixed parts and asks each thing in turn; its one controller makes and drops nodes until the list of what exists matches (`engine/internal/existing`, whose only change is to match). What should exist is worked out each time and never stored, the app names no source, and nothing else makes or drops a node: the rest of the engine has the list to read. That a thing should exist doesn't mean anything relies on it: `Below` is still only what a thing needs.

**A thing that's needed and not read yet isn't ready.** A need whose node isn't made, or hasn't taken in its own file, blocks what needs it (a run, a yes to trust, a stream, the clock) and is never a problem: it's over as soon as the look is.

**6. A node judges only what it owns.** `Verdict()` takes nothing and reads only its node's own facts and what its file says: it can't write, make a slow call or read another node, not even one directly below it. Every node gives a verdict, its problems, and the compiler refuses a node without one; a node that never judges itself says so (`statustree.JudgesNothing`), which isn't the same as finding nothing wrong; a node with runs also gives its activity, whether it's off and whether it's idling. What takes two nodes to judge, the walk combines: a node below offers what it knows (`statustree.Offerer`), and the node above judges from what those directly below it offer (`statustree.Combiner`). A node never works out its own status: one recursion (`engine/internal/statustree`) combines each verdict with the statuses below it, and `Below` is the dependency edge, so status, trust, resolving a run and dependents are walks over one graph. A problem has no kind: a field on it is allowed only if every consumer can handle it without knowing which problem it's looking at. Nothing stores or clears a problem: the judge works them out each time it's asked.

**7. Only the loop writes.** An action changes nothing itself. It builds its changes (`Mutation`s and `Notification`s) and submits them to the loop, which applies them one at a time, under one lock; `submit` returns once they're applied, or with why they were refused. Four things may submit: one of the app's own hooks, an automation's hook, the dispatcher as it lets a run through, and the socket for a person's command.

- **Once `submit` returns, any read sees the change.** An action holds no copy of the graph.
- **A mutation describes the change, not the result:** "add this", never "the list is now these", because the loop applies it to the state as it then stands. A reading is the exception: the newest wins.
- **A command does what a person would do by hand.** What a file or the config says is changed by writing that file and nothing else (`writesFile`): the loop writes it, the thing serializing its typed definition and keeping what a person wrote, and then it's taken in exactly as a person's edit is. The command marks what it wrote, so it's read again whatever the file's size and time say, and answers once that version is taken in and the thing is ready, or with why not. One exception stays on purpose: adding an automation whose earlier file is gone and whose state is still kept pauses it, in the same step as the write. What no file says (trust, a pause, an acknowledgement, a memory, one automation's setting) is changed on the thing.
- **Every mutation changes the state.** One that changes nothing is a bug.
- **The loop alone says the state changed:** each node a mutation changed is one event on the app's stream `state changes`. A person's automation can't hear this stream.
- **Applying a mutation never submits one,** and bulk bytes stay out of the loop: a transcript or a folder is written first, and the loop only moves it into place.

A fact is plain data, swapped whole; whatever is worked out from it belongs in `Verdict()`, never in the state. A definition is the one exception: it's everything a run starts with, so an automation's settings and memories, facts on its node, are applied over its file by one step (`settle`) whenever the file, a setting or a memory changes.

**8. A node, a hook and an installation are three things.**

- A **node** is a thing in the graph, something that can break: `Key()`, `Name()`, `Verdict()` and `Below()`. It has no kind; how it's drawn is the edge's.
- A **hook** is only what runs: a name, the stream and event it hears, what it does, and the handle on its runs (`engine.Hook`). It's never a node, and it holds no state of its own.
- An **installation** is only how a thing got here: where its file is, and whether it's trusted (`Installed`).

A node comes with more in two ways:

- **A thing is tended** by its control loop elements (rule 9), and by a stream it holds, when it's the one thing that reads the outside through it. Neither is a node. Each is made by naming its thing (`g.sensor(thing, …)`, `g.stream(thing, …)`), so the compiler refuses one that belongs to nothing, and its failure is a problem of its thing (`TendingProblems`), beside the thing's own verdict.
- **A `UserDefined`** holds what its file says as its definition, put there only by its own controller that takes its file in (rule 4) and written back typed, through `Define`. From it an automation gives a hook, a stream a stream, an app its scripts. Its parser and its writer sit beside its type, in its own package (`automations`, `streams`, `apps`). Trusting, deleting, settings and noticing a changed file work on `UserDefined`, never a branch on a kind.

So a hook is an automation's, given from its file, or an element of the thing it tends, or a reporter's, which is a node of its own that owns one hook. A stream is a node only when it's a thing in its own right: one I installed, the clock, the status changes, the app's own announcements. A plugin is a node and not a `UserDefined`: its definition is its section of the config file, and it has no trust. The thing itself (`streams.Stream`, `programs.Program`, `prompts.Prompt`) doesn't know whether it's installed: a built-in one is the same type with no file. A hook hears any stream, installed or built in, and a new source of events is a stream.

**9. The app works by control loops.** One event mechanism, streams that give events and the dispatcher that wakes the hooks that asked for them, carries two kinds of work. My automations are my own work, run when their trigger fires: an event and then an action, with nothing held at a value, so no control loop. Control loops keep the app and its world as I asked: each keeps a desired and a current state apart, and works to make the current match the desired.

- **The app's desired state is my settings.** Its current state is what's actually so outside it.
- **An installed thing's desired state is its file and what I set on it.** Its current state is the definition the app holds for it, which its runs start from.

What I want isn't sensed: a controller takes it in from my settings and my files, which are state (rule 4), and a sensor reads only how things are. **Every control loop closes**, one of three ways:

- **The app closes it.** An actuator changes the outside until it matches.
- **I close it.** The node judges itself (rule 6): its verdict puts the gap in the status, with what fixes it, and I act on it.
- **It never leaves the app.** A gap wholly inside the state, a log over its cap, is a controller's to close by itself.

A fact that neither an actuator nor a verdict answers is an open loop, and it goes, with the sensor that fills it.

**Every hook the app owns is a control loop element of the thing it tends, or a reporter's.** One element tends one thing: what a sweep over many things would do is an element on each, so a failure names the thing it's about.

**An element changes only the thing it tends.** A sensor's or a controller's action returns a change typed to its own thing (`ownChange[T]`), so it has no other node to write. What one thing does to another is a wake: a change to one wakes an element of the other, which reads it and changes itself. So every relation between things is declared, and drawn in the loop view. The rule is the control loops': a person's command and the event loop (a run let through, a run ending) are the system's inputs, and change the thing they're about.

State means the app's own, all three sorts of it (rule 4). Everything else is the outside: other programs and their files, the state files, and what the app writes only for people, its log, reports and session folders. Every element may read the state; the three kinds differ in what else each reads and where it writes:

| Element | Reads | Writes | Never |
|---|---|---|---|
| Sensor | the outside, plus the state to know what to check | the state | changes the outside |
| Controller | the state | the state | touches the outside |
| Actuator | the state, plus the outside it keeps, to see what differs | the outside, to make it match the state | writes the state |

**The reporter stands outside the loop.** A change in the status wakes it, and it tells, in notices and log lines, what shouldn't wait until I look: something turning red, and its recovery. It never writes the state or changes the outside, and nothing it does changes what `status` shows.

- **The table is written once, as `Flow`:** what a kind takes in, and how it puts out to the outside and to the state. A sensor's, a controller's and a reporter's action is one function type, `Action`. An actuator gives a `task` instead: what it's asked, and the doing of it, with nothing to submit with. The loop holds each submission to its owner's `Flow`: mutations only from a sensor or a controller, notifications only from a reporter. One that breaks the table is refused, and the run fails. An automation's hook has no `Flow`: it may submit only changes to its own run's entry, and notifications, and a prompt or a program is never given the graph.
- **Telling of something done isn't a reporter's.** The mutation that records it files the notice as it applies.
- **Nothing records its own deeds in the state.** What looks like a record of a deed is either a decision made before the act, which is a controller's, or the result in the world, which a sensor reads. A request to act is a change to the state, which wakes the actuator that acts on it; it is never a hook handed an action.
- **That a hook ran is the loop's bookkeeping.** A run that's let through gets its entry then; any other gets one when it ends, and only if it submitted something, acted, failed, or cleared an earlier failure. The entry of a request acted on says what was asked.
- **Bad news is a fact on the thing it describes.** An element's own run fails only when it couldn't do its job: a sensor's or a controller's failure is shown on its thing and never told; an actuator's is red, told, and comes with what fixes it.
- **Whether a problem interrupts me is the problem's.** One that's only shown says so (`Quiet`); every other red one is told, once for its thing, and so is the thing's recovery.
- **A sensor never reads something only the app writes.** A sensor and an actuator on the same outside thing are for what something else can change, and the app's own write to one of its files doesn't come back as a change.
- **A trigger is one of its owner's reads.** A sensor is woken by the outside or the state, a controller and an actuator by the state, a reporter by the status. The app's controller is woken when a thing's answer to what should exist changes. The clock is state, and so is the watch on my files. A change to the state wakes an element through the stream `state changes`, with its node as the event. Of a change to the state or the status the newest is enough; any other event is read, each one. An element that reads nothing outside is a controller, whatever wakes it. An element may be in force only while something holds of its thing (`onlyWhile`): out of force, nothing wakes it and it isn't listed.
- **To an actuator the event is only a wake-up.** It reads the state as it stands and makes the outside match, so a missed or merged event loses nothing, and since it never writes the state, what it does can't wake it again. It declares its `pace`: how long after a failure it's tried again, or that it isn't, and how often at most it acts if that needs a bound. The waiting is done for it, anything that wakes it is a new try, and it gets no second element on the clock. A request is acted on once, worked or not: its hook's last run says what it was last asked.
- **A loop is bounded.** A change that changes nothing wakes nothing, and an automation runs at most its rate.

What's checked by a tool: the compiler holds that an element's change is its own thing's kind; the loop holds what each kind may submit; `make loopwrites` holds that nothing but the loop writes a node, that an action reaches the loop only through `submit`, that an element's change reaches no other thing, that only the app's controller makes or drops a node (`writers.txt` names what else may, and why), and that a judgement reads only its own node (`judgements.txt` names what else one reads, and why); a test runs every sensor and controller and fails one that changed another thing; a trigger is checked against its owner's `Flow` as the graph is built. What an action reads, and whether it touches the outside, review holds.

**10. A remote is reached only through its protocol.** As a command reaches its own daemon: what it publishes, followed through its session (the remote's own stream `follow <remote>`, heard by its sensor `reach <remote>`); a question, answered by the remote, shown and not kept; a state change, sent for the remote to apply. No copy of a remote's state is kept, and a remote's definitions change only on that machine. The protocol serves only what a frontend or the relay sends.

**11. Events and occurrences are one model, `internal/occurrence`,** and all schedule arithmetic lives there. The clock is a stream like any other, and its event is a schedule; `engine/internal/clock` turns schedules into occurrences and knows nothing of the engine. A trigger is only a stream and an event, and a hook hears one: work that hears two sources is two hooks sharing one action. One `dispatch.Dispatcher` runs every hook, and every run, by hand included, goes through it; stopping a run and letting one through (trust, pauses, the rate cap, staleness) are the dispatcher's.

**12. No cycles between concepts inside a package.** `concepts.txt` (in `engine` and `cli`) gives every non-test file one concept; `make coupling` reports cycles and never fails. A cycle means a boundary is in the wrong place: don't move a function or add an allow-list entry to silence it. Ask whether a concept should be its own package, whether two concepts are one, or whether shared vocabulary belongs in a leaf package; fix the design, then `concepts.txt`. `wiring.go` alone lists the stores, state changes and questions, and orders what runs after a run and what a deletion forgets.

**13. The edge is views only.** `core/internal/edge/*` holds what the frontends draw from, the words everything is said in, every command offered, schedules in words, and the startup wiring. Reading and writing a person's file is not the edge's (rule 8). The rest of the core never imports the edge, and knows no wording.

**14. One thing, one view, no parallel shapes.** A dependency is the thing itself, never a wrapper; a dependent holds one flat list of them, each with `off`. No kind enums or type checks: each thing has one `View` and answers its own questions.

**15. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and is a problem on the app. Steps are never reordered or removed, and only released layouts are migrated from.

**16. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for other OSes; `internal/osboundary`'s test enforces it, and `core/` must cross-compile for Linux and Windows.

**17. A plugin is a section of the config file; none is defined in code.** A plugin is an MCP server a person adds: its command or URL, its account and the permissions it needs. Nothing in the core names one, and the app's own features never go through one. The app's own tools are one list in the engine, which says what each is called, what the model is told, the permission it needs and what calling it does. Each is a node, below what uses it: `notify_me` keeps the notices, with the notifications permission below it. What waits for me to acknowledge is a fact on the node that asked.

**18. The MCP server is the core's, not a plugin.** `mcp serve` is the CLI's commands as tools.

**19. Only `core/autonomator` and `core/serve` are public.** `core/autonomator` is what an app built on the engine starts from; `core/serve` is the client for the serve protocol, and imports only the standard library. Keep them small and change them deliberately. A package only one other uses goes in that one's `internal/`. Nothing app-specific is a literal: names come from `autonomator.App`.
