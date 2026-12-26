---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the layer boundaries (the UI depends only on the CLI; the edge holds only views and their words; the CLI holds no engine logic; the daemon alone holds state and judges, a fact lives in memory, a log in an archive and a person's file on disk, the app is its graph, only the loop writes, a node, a hook and an installation are three things, nodes judge only what they own, the app works by control loops and every loop closes through an actuator or a verdict, every hook the app owns is a sensor, a controller, an actuator or a reporter, and belongs to a node, remotes only through their protocol; a plugin is a folder a person adds and none is defined in code; the MCP server is the core's). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/autonomator, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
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
- **A file** is what a person wrote: an automation, a stream, an app, a plugin, a remote, the config file. It's what they want, and its truth is on disk. The data folder only passes on what's on disk: which files are there, and a version of each (its path, size and time), never what one says. Which files a thing is made of is its kind's to say: a plugin's are its `plugin.yaml` and the code that names, so a folder of modules beside them costs nothing. Each thing takes in its own file when its version there changes, and only then is it triggered: it's read and parsed outside the loop, by its kind's parser, and the loop replaces the definition on that thing's node, whole. So many files changing are as many changes, and they show once: nothing is shown while something still waits to be taken in, and the last one taken in shows it all. A change costs what changed, not what's installed. A file that can't be read or parsed is a problem on its own thing; a folder that can't be read is a problem on the data folder, and what it held stays. Nothing else reads a person's file or keeps a second copy of what it says. A definition is a value, never edited in place, so a run keeps the one it started with.

A command asks the daemon over its socket: a question for what it holds, `status` for a judgement, a change for what happened. It never builds a graph, reads a state file or a person's file, or judges for itself; with the daemon down it says so and does nothing. So a command is given a `Client`, which can only ask. What a command does itself is one list, the methods of `CommandsOwn`: copying in a file I name, a sign-in, a plugin's tools and its connection, Claude Code's status line, an update, uninstalling, and saving an export or a report.

**5. The app is its graph.** Everything the daemon does is a hook, run by the one dispatcher, or a stream, run by the one stream runner: no goroutine, ticker, watcher or loop of its own beside them. Every hook and every stream belongs to a node (rule 8), so anything that can fail fails on a node and shows in the status, and anything that runs shows in its hook's runs. There is one graph, and it holds the methods that find and walk its nodes: no read-only copy, no second type to read it through. Only what carries the graph sits outside it: the loop, the dispatcher, the stream runner, the socket and the archive.

**Only the app decides what exists. Everything else reports what it holds.** A thing says what should exist because of it (`Implies`): the data folder the things its files name, a thing what it needs, and itself for as long as it still holds something of its own (trust, a run, what it was told). The app's node starts from its fixed parts and asks each thing in turn; its one controller makes and drops nodes until the list of what exists matches (`engine/internal/existing`, whose only change is to match). What should exist is worked out each time and never stored; the list remembers what each thing last answered, which is the one way a changed answer is noticed, and the log says what it changed. The app names no source, and nothing else makes or drops a node: the rest of the engine has the list to read. That a thing should exist doesn't mean anything relies on it: `Below` is still only what a thing needs.

**A thing is taken in, and then it may be due a check.** A need whose node isn't made, or hasn't taken in its own file, blocks what needs it (a run, a yes to trust, a stream, the clock) and is never a problem: it's over as soon as the look is. A reading that something has since made old, a backend's under settings that changed or an automation's of a folder it no longer runs in, is only due another check: the thing says it isn't checked yet, offers nothing, and nothing judged from the old reading is told. It holds no run back: a run has what would stop it checked again before it's refused.

**6. A node judges only what it owns.** `Verdict()` takes nothing and reads only its node's own facts and what its file says: it can't write, make a slow call or read another node, not even one directly below it. Every node gives a verdict, its problems, and the compiler refuses a node without one; a node that never judges itself says so (`statustree.JudgesNothing`), which isn't the same as finding nothing wrong; a node with runs also gives its activity, whether it's off and whether it's idling. What takes two nodes to judge, the walk combines: a node below offers what it knows (`statustree.Offerer`), and the node above judges from what those directly below it offer (`statustree.Combiner`). A node never works out its own status: one recursion (`engine/internal/statustree`) combines each verdict with the statuses below it, and `Below` is the dependency edge, so status, trust, resolving a run and dependents are walks over one graph. A problem has no kind: a field on it is allowed only if every consumer can handle it without knowing which problem it's looking at. Nothing stores or clears a problem: the judge works them out each time it's asked.

**7. Only the loop writes.** An action changes nothing itself. It hands its change over, and its hook gives it to the loop, which applies changes (`Mutation`s) one at a time, under one lock; `apply` returns once they're applied, or with why they were refused. Four things may change the state: a sensor or a controller, the app's bookkeeping of a run, the event loop (an automation as it hears an event, the dispatcher as it lets a run through), and the socket for a person's command.

- **Once `apply` returns, any read sees the change.** An action holds no copy of the graph.
- **A mutation describes the change, not the result:** "add this", never "the list is now these", because the loop applies it to the state as it then stands. A reading is the exception: the newest wins.
- **A command does what a person would do by hand.** What a file or the config says is changed by writing that file and nothing else (`writesFile`): the loop writes it, the thing serializing its typed definition and keeping what a person wrote, and then it's taken in exactly as a person's edit is. The command marks what it wrote, so it's read again whatever the file's size and time say, and answers once that version is taken in and the thing is ready, or with why not. One exception stays on purpose: adding an automation whose earlier file is gone and whose state is still kept pauses it, in the same step as the write. What no file says (trust, a pause, an acknowledgement, a memory, one automation's setting) is changed on the thing.
- **Every mutation changes the state.** One that changes nothing is a bug.
- **The loop alone says the state changed:** each node a mutation changed is one event on the app's stream `state changes`. A person's automation can't hear this stream.
- **Applying a mutation never starts another,** and bulk bytes stay out of the loop: a transcript or a folder is written first, and the loop only moves it into place.

A fact is plain data, swapped whole; whatever is worked out from it belongs in `Verdict()`, never in the state. A definition is the one exception: it's everything a run starts with, so an automation's settings and memories, facts on its node, are applied over its file by one step (`settle`) whenever the file, a setting or a memory changes.

**8. A node, a hook and an installation are three things.**

- A **node** is a thing in the graph, something that can break: `Key()`, `Name()`, `Verdict()` and `Below()`. It has no kind; how it's drawn is the edge's.
- A **hook** is only what runs: a name, what triggers it and what it does (`engine.Hook`). Everything the app does in reaction to something is a hook; a node owns hooks, and is never one. A hook holds no state of its own, only its last runs.
- An **installation** is only how a thing got here: where its file is (`FromFile`), and, for what runs here, whether it's trusted (`Installed`).

A node comes with more in two ways:

- **A thing is tended** by its control loop elements (rule 9), and by a stream it holds, when it's the one thing that reads the outside through it. Neither is a node. Each is made by naming its thing (`g.sensor(thing, …)`, `g.stream(thing, …)`), so the compiler refuses one that belongs to nothing, and its failure is a problem of its thing (`TendingProblems`), beside the thing's own verdict.
- **What a file defines** holds what its file says as its definition, put there only by its own controller that takes its file in (rule 4) and written back typed, through `Define`. From it an automation gives a hook, a stream a stream, an app its scripts, a plugin its server, a remote its address. Its parser and its writer sit beside its type, in its own package (`automations`, `streams`, `apps`, `plugins`, `remote`). Adding, deleting and noticing a changed file work on anything a file defines, and trusting and settings on what needs trust (`needsTrust`), never a branch on a kind.

An automation is the whole thing; the hook it owns is its automator. The app's own hooks are the sensors, controllers, actuators and reporters. A stream is a node only when it's a thing in its own right: one I installed, the clock, the app's own announcements. A plugin is defined by its file and trusted, like an automation; an account of one is read with its plugin's file, as a prompt is with its partials, so it says itself what stops it. A remote is defined by its file and has no trust: what it names runs on the other machine. The thing itself (`streams.Stream`, `programs.Program`, `prompts.Prompt`) doesn't know whether it's installed: a built-in one is the same type with no file. A hook hears any stream, installed or built in, and a new source of events is a stream.

**9. The app works by control loops.** One event mechanism, streams that give events and the dispatcher that triggers the hooks that asked for them, carries two kinds of work. My automations are my own work, run when their trigger fires: an event and then an action, with nothing held at a value, so no control loop. Control loops keep the app and its world as I asked: each keeps a desired and a current state apart, and works to make the current match the desired.

- **The app's desired state is my settings.** Its current state is what's actually so outside it.
- **An installed thing's desired state is its file and what I set on it.** Its current state is the definition the app holds for it, which its runs start from.

What I want isn't sensed: a controller takes it in from my settings and my files, which are state (rule 4), and a sensor reads only how things are. **Every control loop closes**, one of three ways:

- **The app closes it.** An actuator changes the outside until it matches.
- **I close it.** The node judges itself (rule 6): its verdict puts the gap in the status, with what fixes it, and I act on it.
- **It never leaves the app.** A gap wholly inside the state, a log over its cap, is a controller's to close by itself.

A fact that neither an actuator nor a verdict answers is an open loop, and it goes, with the sensor that fills it.

**A sensor, a controller and an actuator are the control loop elements.** One element tends one thing: what a sweep over many things would do is an element on each, so a failure names the thing it's about.

**An element changes only the thing it tends.** A sensor's or a controller's action returns a change typed to its own thing (`ownChange[T]`), so it has no other node to write. What one thing does to another is a trigger: a change to one triggers an element of the other, which reads it and changes itself. So every relation between things is declared, and drawn in the loop view. The rule is the control loops': a person's command and the event loop (a run let through, a run ending) are the system's inputs, and change the thing they're about.

**Every hook is a flow: what can trigger it, and what it puts out.** Each type has one kind of each, and that's a line of one table in the code (`hook.go`):

| Hook | Triggered by | Puts out |
|---|---|---|
| Sensor | the outside | state |
| Automator | the outside | the outside |
| Controller | a state change | state |
| Actuator | a state change | the outside |
| Reporter | a snapshot | the outside |

- **State** is the app's own, all three sorts of it (rule 4). **The outside** is everything else: the clock, other programs and their files, the state files, the watch on my files, what the app has announced, and what it writes only for people (its log, reports and session folders).
- **A state change stream** only says that something changed: who it triggers has to act on how things are now, so it looks for itself.
- **A snapshot stream** says what something is: each event carries a snapshot, worked out from state. It remembers the last one and sends the next only if it's different; one thing alone puts snapshots on it, and if the last is lost, it's worked out again. The status is one.
- **The clock is outside**, so only sensors and automators hear it. What else depends on time passing is triggered by what a sensor writes down: the clean-ups run when the hour changes, a fact on the clock.
- **Reading is looser.** Any hook may read the state, a sensor to know what to check. A controller never reads the outside, or it would be a sensor. An actuator reads the outside it keeps, to see what differs.
- **An automator is permissive outside:** a prompt or a program does as it pleases there. It's never given the graph, so it can't change the state; the record of its run is the app's bookkeeping.

**The reporter stands outside the loop.** A snapshot triggers it, and it tells, in notices and log lines, what shouldn't wait until I look: something turning red, and its recovery. It never writes the state or changes the outside, and nothing it does changes what `status` shows. The reporters belong to the app's node, where a failed one shows.

- **Telling of something done isn't a reporter's.** The mutation that records it files the notice as it applies.
- **Nothing records its own deeds in the state.** What looks like a record of a deed is either a decision made before the act, which is a controller's, or the result in the world, which a sensor reads. A request to act is a change to the state, which triggers the actuator that acts on it; it is never a hook handed an action.
- **That a hook ran is the loop's bookkeeping.** A run that's let through gets its entry then; any other gets one when it ends, and only if it changed or told something, acted, failed, or cleared an earlier failure. The entry of a request acted on says what was asked.
- **Bad news is a fact on the thing it describes.** An element's own run fails only when it couldn't do its job: a sensor's or a controller's failure is shown on its thing and never told; an actuator's is red, told, and comes with what fixes it.
- **Whether a problem interrupts me is the problem's.** One that's only shown says so (`Quiet`); every other red one is told, once for its thing, and so is the thing's recovery. A run's problem that another node's problem stopped says which (`StoppedBy`): it's told there, once for everything it stopped. It's told on what it stopped only when that node is well again and the stop was never told, so nothing red goes untold.
- **A thing has one check:** the sensor that reads it, on its schedule and whenever it's asked for (`g.check`). A command that changed something outside the daemon, a sign-in or an update, names the things to check and tells the daemon nothing else.
- **A sensor never reads something only the app writes.** A sensor and an actuator on the same outside thing are for what something else can change, and the app's own write to one of its files doesn't come back as a change.
- **A hook may have several triggers**, all of its flow's one kind, if it does the same thing whichever triggered it. A change to the state triggers through the stream `state changes`, with its node as the event (or `the hour`, or a changed answer to what should exist), and there the newest is enough; every other event is read, each one, so a reporter misses no answer. A trigger may count only while something holds (`onlyWhile`): a hook with none that counts isn't listed.
- **To an actuator the event only says something changed.** It reads the state as it stands and makes the outside match, so a missed or merged event loses nothing, and since it never writes the state, what it does can't trigger it again. It declares its `pace`: how long after a failure it's tried again, or that it isn't, and how often at most it acts if that needs a bound. The waiting is done for it, anything that triggers it is a new try. A request is acted on once, worked or not: its hook's last run says what it was last asked.
- **A loop is bounded.** A change that changes nothing triggers nothing, and an automation runs at most its rate.

What's checked by a tool: the compiler holds that an element's change is its own thing's kind, and what each type of hook can be triggered by and put out; `make loopwrites` holds that every hook is a line of the table, that nothing but the loop writes a node, that an action changes nothing itself, that an element's change reaches no other thing, that only the app's controller makes or drops a node (`writers.txt` names what else may, and why), and that a judgement reads only its own node (`judgements.txt` names what else one reads, and why); a test runs every sensor and controller and fails one that changed another thing. Review holds what an action reads, and that one thing alone puts snapshots on a stream.

**10. A remote is reached only through its protocol.** As a command reaches its own daemon: what it publishes, followed through its session (the remote's own stream `follow <remote>`, heard by its sensor `reach <remote>`); a question, answered by the remote, shown and not kept; a state change, sent for the remote to apply. No copy of a remote's state is kept, and a remote's definitions change only on that machine. The protocol serves only what a frontend or the relay sends.

**11. Events and occurrences are one model, `internal/occurrence`,** and all schedule arithmetic lives there. The clock is a stream like any other, and it's dumb: on the minute and the half minute, and at once after a sleep, it gives a tick, which says the time and when it last ticked, and it knows nothing of who hears it. What hears a tick works out what's due: one of the app's own hooks when a time of its schedule falls in the tick, an automation from its place, a fact on its node (`occurrence.Listener`). A tick that brings nothing due changes nothing. A trigger is a stream and an event. An automation's file gives one, and its automator also hears the clock while the automation has a schedule, a time it left off at, an event it expects or a run to catch up on. One `dispatch.Dispatcher` runs every hook, and every run, by hand included, goes through it; stopping a run and letting one through (trust, pauses, the rate cap, staleness) are the dispatcher's.

**12. No cycles between concepts inside a package.** `concepts.txt` (in `engine` and `cli`) gives every non-test file one concept; `make coupling` reports cycles and never fails. A cycle means a boundary is in the wrong place: don't move a function or add an allow-list entry to silence it. Ask whether a concept should be its own package, whether two concepts are one, or whether shared vocabulary belongs in a leaf package; fix the design, then `concepts.txt`. `wiring.go` alone lists the stores, state changes and questions, and orders what runs after a run and what a deletion forgets.

**13. The edge is views only.** `core/internal/edge/*` holds what the frontends draw from, the words everything is said in, every command offered, schedules in words, and the startup wiring. Reading and writing a person's file is not the edge's (rule 8). The rest of the core never imports the edge, and knows no wording.

**14. One thing, one view, no parallel shapes.** A dependency is the thing itself, never a wrapper; a dependent holds one flat list of them, each with `off`. No kind enums or type checks: each thing has one `View` and answers its own questions.

**15. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and is a problem on the app. Steps are never reordered or removed, and only released layouts are migrated from.

**16. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for other OSes; `internal/osboundary`'s test enforces it, and `core/` must cross-compile for Linux and Windows.

**17. A plugin is a folder a person adds; none is defined in code.** A plugin is an MCP server a person adds: its command or URL, its account and the permissions it needs. Nothing in the core names one, and the app's own features never go through one. The app's own tools are one list in the engine, which says what each is called, what the model is told, the permission it needs and what calling it does. Each is a node, below what uses it: `notify_me` keeps the notices, with the notifications permission below it. What waits for me to acknowledge is a fact on the node that asked.

**18. The MCP server is the core's, not a plugin.** `mcp serve` is the CLI's commands as tools.

**19. Only `core/autonomator` and `core/serve` are public.** `core/autonomator` is what an app built on the engine starts from; `core/serve` is the client for the serve protocol, and imports only the standard library. Keep them small and change them deliberately. A package only one other uses goes in that one's `internal/`. Nothing app-specific is a literal: names come from `autonomator.App`.
