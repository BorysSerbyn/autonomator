---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the app's axioms, rules and boundaries (the UI depends only on the CLI; the edge holds only views and their words; the CLI holds no engine logic; the daemon alone holds state and judges, the app is its graph, only the writer writes, streams push, a hook returns a mutation, a job or events and the dispatcher runs only jobs, nodes judge only what they own, the app works by control loops and every loop closes through an actuator or a verdict, every hook the app owns is a controller, a sensor, an actuator, an evaluator or a reporter, and belongs to a node, the status is worked out by evaluators, remotes only through their protocol; what a person adds is a file or a folder of its own and none is defined in code). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/autonomator, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
---

# Coding standards

## Values

**1. Complexity is the enemy.** Complexity is the length of the explanation: everything a reader must hold to predict what the code does — every type, case, condition, flag and exception. It is not how hard the ideas are. A clever design that captures the problem whole is complicated but not complex, and welcome when it makes that explanation shorter. A pile of simple types, flags and special cases is easy line by line and complex as a whole. The same behaviour can almost always be explained with much less; you just have to be creative. Lines and type counts are symptoms, not the measure.

**2. Tests aren't free.** Fewer is better; weigh each one, and ask for a test only when it's worth the weight it adds to every later change. Tests check behaviour, never structure: what a command prints, what lands on disk, what runs and when, through a package's public surface. A test that blocks a refactor without guarding behaviour gets rewritten or deleted.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Names and structure say what code does; a reason that shapes the app goes in `docs/Spec/Technical Decisions.md`, a behaviour the app promises goes in the requirements, and any other reason goes in the commit message. Only compiler and tool directives stay, and text that is data (YAML, Dotprompt templates, docs, generated contracts, the installer's header that `install.sh --help` prints); contract descriptions are `desc` struct tags.

**6. One model, changed one way.** The app keeps one model of itself and of what it believes about the world around it: everything it is and everything it relies on is a thing in that model, holding what the app currently knows about it. The model changes through a single writer, and each kind of work moves information in one direction only. Nothing is known that the model doesn't hold, and nothing changes that the model doesn't show, so at any moment I can say what the app believes, how it came to believe it, and what it will do. A change that keeps knowledge beside the model, or changes it some other way, is wrong however well it works. The axioms are this model, and the rules are how the code holds it.

## Terms

- **The floor** is the Kolmogorov complexity of the behaviour: the length of the shortest possible explanation of what it does. It belongs to the problem, not to our code, and only changing the requirements lowers it.
- **Complexity** is everything above the floor. It lives in one of two places, each with its own cure; find out which before fixing it:
  - **In the model**, the concepts we think in and how they relate. A wrong model makes every explanation long however clean the code is, and only rethinking the problem fixes it.
  - **In the implementation**, code longer than the model needs: duplication, parallel shapes, leftover wrappers. Routine cleanup fixes it.
- **Complicated** means hard to grasp, which is not complex. A design close to the floor may ask more of the reader per sentence; that's fine.
- **Complected** (Rich Hickey's word): braided together so the parts can't be understood apart. It's what makes complicated code bad, and how complexity gets in.

## Axioms

An axiom says what something is: take one away, and it's a different app. Each builds only on those above it. They come from considering these concepts, and they click with them in mind:

- **Outside vs inside**
- **Desired state vs current state**
- **Cause and effect**

**State** is what the app knows, and what I want: the **inside**. Everything else is the **outside**.

**A node** is a thing the app is made of, or relies on. It can break.

**The graph** is the nodes, and what each needs.

**An event** is something that happened.

**A stream** is where events come from.

**A trigger** has a stream, and which of its events matter.

**A hook** has an action, and the triggers that set it off.

**The main loop** is the app at work: an event sets off a hook, what the hook does changes something, and that change is an event.

**A control loop** is a loop inside the main loop. It keeps the inside and the outside in homeostasis.

## Rules

What must hold for the axioms to stay true.

**1. Every hook is a flow.** The sequencer hands its triggers an event, and if one wants it, runs its action. **The action returns a mutation, a job or events, and nothing else**: the writer applies the mutation, the dispatcher queues and runs the job, and the events go out on the pipe the hook feeds. Each type has its own kind of thing that sets it off (a controller and an evaluator have two) and one it returns, which is all its constructor in looper takes:

| Hook | From | To | Triggered by | Its action returns | What it does |
|---|---|---|---|---|---|
| **Sensor** | outside | inside | the outside | a mutation | reads how things are |
| **Controller** | inside | inside | a state change, or a pipe | a mutation | bridges what's desired and what is |
| **Evaluator** | inside | inside | a state change, or a pipe | events, for its pipe | turns its pipe's inputs into one output |
| **Actuator** | inside | outside | a state change | a job | makes the outside match |
| **Reporter** | inside | outside | a pipe | a job | tells whoever follows what changed |
| **Automator** | outside | outside | the outside | a job | runs an automation |

- **This is about what an action returns,** not what it does on the way: a sensor reads the outside in its action, however long that takes, and returns a mutation.
- **Every stream is one of three types,** by where its news comes from. Polled, pushed and live only describe one:
  - **An outside stream** brings in what happens outside, what I ask for included. `app-events` is one: it follows what the app has told someone, as a phone does.
  - **A state stream** belongs to one piece of the state, which notices that it changed, whoever changed it. It may listen to other state streams to cover more, never in a circle, and only passes their signal on: one that has to look is an evaluator.
  - **A pipe** is a stream with a hook that feeds it, its evaluator.
- **A signal is an event that only says "look again".** A stream that reports the state gives nothing else, so an actuator, and a controller but for pipes, act on how things are now. An event says more only where one doesn't replace the last.
- **A pipe is inside,** as state is: it's worked out from it. So what I'm told of is written down by a controller that hears the status, and sent to whoever follows by a reporter.
- **An automator's trigger is what I wrote in the automation's file:** the clock passes a time of its schedule, or the stream I named has the event I named.
- **The clock is outside**, so only sensors and automators hear it. What else depends on time is triggered by what a sensor writes down, such as the hour.
- **Reading is looser.** Any of the app's own hooks but an evaluator may read the state as it likes, a sensor to know what to check. Of those, only a sensor and an actuator read the outside, the actuator to see what differs.
- **A job sends no events,** a run's included. An actuator changes the outside and ends, and knows nothing of sensors: that it worked is a sensor's to see. What a sensor misses is mended in the sensor, by looking more often or being told.
- **An automator's job does as it pleases outside,** and is never given the graph, so it can't change the state.

**2. The daemon alone holds state, each piece in one place.** What the app remembers past the execution of a flow is state, and it's held on a node, what's running now and what was looked up once and kept included. What's queued and running is the dispatcher's, in memory only: an automation asks it, and keeps no copy. A log only says what happened: the app may ask it, and never changes it to steer itself. The only reason for a second copy is that one is desired and the other current.

- **What's bounded is in memory**, on the node it describes: trust, a pause, a sign-in that works. Its state file is outside the state: a copy for a restart, which leaves out what's already on disk.
- **What grows without a bound is on disk**, behind an `archive.Archive`: runs, spend, notifications. What the archive can tell is never kept in memory beside it.
- **What a person wrote is a file**, and it's the desired state: the one part of the state I write myself. The current one is the definition on its thing's node, taken in whole by that thing's own controller. Nothing else reads the file. A definition is never edited in place, so a run keeps the one it started with.
- **A command does what a person would do by hand.** What a file says is changed by writing that file and nothing else, then taken in as a person's edit is. What no file says is changed on the thing.
- **What changes something waits, what reads never does.** A command that makes a change returns once it's in effect, or says why it couldn't be made. In effect means the graph matches and the app has tried what follows, such as opening an app; if that fails, the command still succeeds and the status shows it. It waits a minute at most for a hook that hangs. So whatever reads next, `autono status` included, returns at once and has the change in it.
- **What can be worked out from state isn't state,** an evaluator's output included. Two exceptions: an automation's settings and memories are applied over its definition (`settle`), so it's everything a run starts with, and the graph is written down, so a line that moves is a state change.

**3. Nothing runs beside the graph.** Everything the daemon does is a hook or a stream, and each belongs to one node, so whatever can fail shows in the status, except an evaluator, which the status is made of. A hook holds no state of its own but when it last ran and for what, and a pipe its last output. That a hook failed is state on its thing. No goroutine, ticker or watcher beside them. What runs the main loop isn't beside the graph either, it's part of the app's own node: the sequencer, the writer, the dispatcher and the runner of live streams. A polled stream is read by a sensor of its own thing, which writes its events and how far it has read in one go. Only the socket and the archive sit outside.

- **The graph is kept by an internal control loop.** The app holds the **desired graph**: which things should exist, and the lines between them, by name. One controller keeps it to what each thing says (`Implies`): what should exist because of it, and where its lines go. Another makes the real graph match: the nodes, and on each its lines to the nodes it needs (`Below`), which is all that anything else reads. Only what's desired names a node: current state points at it, and what has a line to a node follows the line. A name stays where something is said from outside, saved, shown, or passed along the main loop.
- **At first there's only the app.** Starting up is copying its **boot graph**, the parts it can't do without, onto the desired graph. The controllers build those, the data folder among them, and what's in the data folder is added to the desired graph in turn.
- **Nothing begins on a thing that should no longer exist,** a run or a claim on an app included.
- **Existing isn't being needed.** A file makes a thing exist, and nothing needs it for that.
- **A thing that hasn't taken in its file isn't ready.** It blocks what needs it, and that's never a problem.

**4. A node judges only what it owns.** A node's verdict gives its problems, from that node's own state and the clock's last tick: it can't write, make a slow call or read another node, not even one directly below it. A node that never judges itself says so (`judgesNothing`).

- **What takes two nodes to judge, the status combines.** A node's verdict offers what it knows (`Offers`), and the status of the one above judges from what those directly below it offer (`Combines`). Trust and what may run are walks over the same graph, by `Below`.
- **A problem has no kind, and is never stored.** A field on it is allowed only if every consumer can handle it without knowing which problem it's looking at.

**5. Only the writer writes.** An action hands over its change, a **mutation**, and the writer applies them one at a time. Once `apply` returns, any read sees the change, so an action holds no copy of the graph.

- **The writer knows nothing of hooks or streams.** A value notices itself that it changed, so no code has to list what a change touched. Its stream says so once the whole mutation is in.
- **A mutation describes the change, not the result:** "add this", never "the list is now these". A reading is the exception: the newest wins.
- **Every mutation changes the state.** One that changes nothing is a bug, except from the controller that keeps what should exist: it compares inside the mutation, or a change that came in between would be lost.
- **Applying a mutation never starts another,** and bulk bytes stay out of the writer: they're written first, and the writer only moves them into place.

**6. Nothing bypasses the main loop.** Every event goes through the **sequencer**, and only it starts a hook. A stream says what happened, and knows nothing of who listens. The sequencer hands it to each hook that's subscribed, whose trigger says whether it wants it. The action returns a **mutation**, which the writer applies, a **job**, which the dispatcher queues and runs, or events, which go straight onto its pipe. Each knows only the next: the dispatcher knows nothing of triggers or actions.

- **The sequencer holds who's subscribed to what.** One controller keeps that matching what the triggers ask for. A new subscriber to something inside is told so, and looks once. Evaluators that hear each other in a circle are refused.
- **A hook gets its events one at a time,** the next once it's done with the last. The same event never waits twice. Ones that differ are never grouped, except that a sensor or an evaluator, which only looks at how things are, runs once for all that waits (`onceforall.go`).
- **A trigger only filters.** It says whether an event is one its hook wants: which events, at which times, and only while what holds (`onlyWhile`). It works out nothing else, and keeps nothing. A hook may have several if it does the same thing whichever fires.
- **One event fires a hook once at most, and its action returns one job at most.** What was missed, or marked to catch up on, is taken one at a time. An automation that takes batches has its waiting jobs run as one. A sensor or a reporter is given every event. Whoever pushes the events decides how many there are: a trigger never adds one.
- **Only the dispatcher runs a job.** The job holds everything it takes to run it. The dispatcher waits for its turn and for what it needs, and checks right before it starts that it still may (trust, pauses, the rate cap, staleness).
- **Hooks go in order: one waits until what it reads has settled,** so that what's shown and done comes from a finished state. Controllers go until none has anything left, then evaluators from the bottom up, then actuators and reporters. While the graph is being built, every other hook waits, up to a minute if one that builds it hangs. For the rest, the later ones wait about a second at most, and have to be correct even if they didn't wait. Nothing waits for pruning.
- **Two hooks run an automation, and build their jobs the same way.** Its automator hears what I wrote in its file, and a run I ask for by hand, on the stream `what's asked for`, which only commands put anything on. Its actuator runs what it missed, and the gaps I asked to catch up on. Pausing stops all but what I ask for.
- **A run is in the history before it starts,** unless it's a dry run: the dispatcher writes its line, and only then is it running. It writes how it ended in the same line, and only then lets go of the job. The history never knows what's queued.
- **Missed is what should have run, less what's queued, running or in the history.** The actuator works that out when it's triggered and keeps none of it, so a time lost in a crash is found again. An event is only ever waiting in memory, and is lost when the app stops. After a long time off, only the newest time runs. A time that's skipped is forgotten if only the latest run counts, and gets a line, "not run", if every run does.
- **A gap is a line in the history that didn't work,** where every run counted then and none has worked for the same time or event since. The automation keeps only what I asked for: which ones I dismissed or want to catch up on, and the times I backfilled, which are gaps before they have a line.
- **An automation runs unless something under it is red.** Its own colour is never asked: it says how the last run went. An event that comes meanwhile waits in the dispatcher. A time doesn't wait and gets no line, so it's missed. Both run once nothing under it is red, unless they're too old by then. A run that failed was tried, so it's never missed.
- **It's bounded.** An automation runs at most its rate.

**7. Every control loop closes,** one of two ways:

- **The app closes it.** An actuator changes the outside until it matches.
- **I close it.** The node's verdict puts what differs in the status, with what fixes it, and I act on it.

A reading that neither an actuator nor a verdict uses is an open loop, and it goes, with the sensor that reads it.

- **The controller is where desire comes in.** What I want isn't sensed: it's in my settings and my files, and a controller takes it in. A sensor reads only how things are.
- **An internal control loop has no outside,** so it's made of controllers alone, and they close it. The graph's is one: desired and current are both inside. So is a log over its cap.
- **My automations aren't control loops.** They're my own work: an event, and then an action. That none of their runs is missed is one, which the app adds to each.

**8. A hook changes the state of its own thing only. The app's controllers may change any thing's.** So a failure names the thing it's about. What one thing does to another is a trigger: a change to one triggers a hook of the other, which reads the first and changes its own thing. So every relation between things is declared, and drawn in the loop view.

- **A thing has one check:** the sensor that reads it, on its schedule and whenever it's asked for (`g.checks`). A command that changed something outside only names the things to check.
- **A sensor never reads something only the app writes,** and the app's own write to a file doesn't come back as a change.
- **An actuator declares its pace (`looper.Pace`):** how long after a failure it's tried again, if at all, and how often at most it acts.
- **Nothing records its own deeds in the state.** What looks like one is either a decision made before the act, a controller's, or the result in the world, which a sensor reads. A request to act is a change to the state, and it's acted on once, worked or not.

**9. Bad news belongs to the thing it describes.** The status shows it there, and I'm told only what shouldn't wait until I look: something turning red, and its recovery. Nothing a reporter does changes what the status shows.

- **Whether a problem interrupts me is the problem's to say.** One that's only shown says so (`Quiet`). Every other red one is told once, on what caused it (`StoppedBy`), not on everything it stopped.
- **When a hook fails, its thing has the problem,** unless it's an evaluator. A sensor's or a controller's is shown and never told. An actuator's is red, told, and comes with what fixes it.
- **A hook has a minute, unless it declares another time,** and so has its job; an automation's has its own limit. Past it, it's stuck: it isn't stopped, but its thing is red and told until it finishes.
- **Telling of something done isn't a reporter's:** the mutation that records it files the notice.

**10. Whatever is followed is a tree of pipes,** the status first of all, from the state at the bottom to what the watch shows at the top. Inputs go into a pipe, its **evaluator** turns them into one output with a pure function, and the output goes out on the pipe, to whoever listens. If nothing needs the output pushed to it, there's no pipe, only the function.

- **The evaluator's triggers are the source of truth.** They're listed once, and they're its inputs: pieces of state, and the outputs of other pipes. Its function takes exactly those, or it doesn't compile, so the same inputs always give the same output. Between things, the triggers follow the lines of the graph.
- **Nothing pulls on it.** The evaluator runs when an input changes, and a new output goes out only if it's different. The pipe keeps the last one. Whoever listens is given the last output of each pipe it hears, and keeps no copy.
- **What isn't listening calls the function.** It lives on its thing. Given its inputs, it uses them, as in the evaluator. Given nothing, it calls the function behind each of its inputs, all the way down to the state, as for `autono status`.
- **It never waits.** If an input has had no output yet, its action returns nothing, and the next event starts it from scratch.
- **An evaluator never subscribes itself.** The controller that keeps all subscriptions does.
- **A thing's verdict is one, and its status another,** worked out from its verdict and the statuses of what's below it, which carry what those nodes offer.
- **The watch only shows what it's pushed.** The newest output is the pipe's; all that's kept for each follower is what it follows, and that there's something newer. It may be a split second behind. The status, asked for or watched, is grey until the app has started (the data folder has been read, and the graph is as desired) and everything at the bottom of the tree has been heard once.
- **If an evaluator fails, there's no status.** It's the machinery the status is made of, so its failure isn't a problem of its thing. It has no output any more, so nothing above it has one either, and the status the watch last showed runs out.

**What checks these rules:**

- **The compiler:** what each type of hook hears and returns, that an evaluator's function takes what its triggers name, that only the sequencer starts a hook, that only one controller makes what should exist and one subscribes the evaluators, that a controller or a sensor changes only its own kind of thing, but for the app's controllers, that nothing changes a value or what's kept on disk without a write, which only the writer hands out, and that only the dispatcher runs a job.
- **The app as it runs:** that a hook changes only its own thing, but for the app's controllers, at every write. One that's refused changes nothing in memory, and shows as failed.
- **`make writes`:** that a value on a node says itself that it changed, an action changes nothing itself, an evaluator's function uses nothing but its inputs, and nothing is remembered beside the graph. `judgements.txt` and `besidethegraph.txt` name the exceptions, and why.
- **Review:** what an action reads.

## Boundaries

Where things live, and what the parts may know of each other. These come from the values, decoupling above all. The parts are the **core** (the engine, the daemon that runs it, and the CLI), the **frontends** that show it, and the **remotes**, which are other cores.

**11. Frontends depend only on the CLI.** They act only by running `autono` commands and show what they print as is: they read no core files, compute nothing and hard-code no setting keys. Their one judgement is that a missing or expired (`validUntil`) status is red. Need something new? Add a `--json` command or field in Go, then display it.

**12. The core doesn't know who calls it.** The CLI is the API (`contracts/`; run `make contracts` when a `--json` shape changes). No caller-specific branches, wording or colours.

**13. The CLI holds no engine logic, and no state.** It parses arguments, asks the daemon, prints and prompts. A command is given a `Client`, which can only ask; what it may do itself is one list, `CommandsOwn`. What anything else would also need to know is worked out in the engine: never two copies of a rule, never a callback into the CLI. Two things break this on purpose: Claude Code's status line, and the api backend's settings.

**14. The edge is views only.** `core/internal/edge/*` holds what the frontends draw from, the words everything is said in, and the startup wiring. The rest of the core never imports it, and knows no wording.

**15. A remote is reached only through its protocol.** What it publishes is followed, a question is put to it, and it replies, and a change is sent for it to apply. No copy of its state is kept, and its definitions change only on that machine. The protocol serves only what a frontend or the relay sends.

**16. No cycles between concepts inside a package.** `concepts.txt` gives every non-test file one concept, and `make coupling` reports cycles. A cycle means a boundary is in the wrong place: fix the design, then `concepts.txt`, and never add an entry to silence it.

**17. One thing, one view, no parallel shapes.** A dependency is the thing itself, never a wrapper. No kind enums or type checks: each thing has one `View` and speaks for itself, and a built-in stream or program is the same type as an installed one. Model backends sit behind `llm.Backend`, never branched on by name.

**18. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and is a problem on the app. Steps are never reordered or removed, and only released layouts are migrated from.

**19. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for the others. `core/` must cross-compile for Linux and Windows.

**20. What I add is a file or a folder of its own, and the code defines none of it.** That's any automation, stream, app, plugin or remote I add: dropping one in the data folder adds it, and taking it out removes it. The config file holds only preferences. The core names nothing I add, and the app's own features never go through one.

**21. Only `core/autonomator`, `core/serve` and what an app draws its own pages with (`appwindow`, and `AutonomatorApp` in Swift) are public.** Keep them small and change them deliberately; `core/serve` imports only the standard library. What runs the main loop is `core/internal/looper`, which knows nothing of autonomator and imports only the standard library; the linter holds that. Its insides are in its `internal/`, and only a test opens a loop up (`loopertest`). A package only one other uses goes in that one's `internal/`, and `internal/mcp` knows nothing of plugins, secrets, the engine or the CLI. Nothing app-specific is a literal: names come from `autonomator.App`.

**22. Events and occurrences live in one package, `internal/occurrence`,** with all schedule arithmetic. An occurrence is one time an automation is due. The clock knows nothing of who hears it.
