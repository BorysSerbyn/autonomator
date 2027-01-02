Back to [[Home]]. Driven by the [[Spec/Scope|Scope]] and the [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]]. Terms are in the [[Glossary]].

The decisions that shape the app: what it's built with, what it is, how its parts fit, and how machines reach each other. A decision says what was chosen, why, and what was rejected. What the app promises is in the requirements, and the rules the code follows are in the `coding-standards` skill.

**The principle behind them.** The app keeps one model of itself and of what it believes about the world around it. Everything it is, and everything it relies on, is a thing in that model, and each thing holds what the app currently knows about it. The model changes in one way only, through a single writer, and each kind of work may move information in one direction only. Nothing is known that the model doesn't hold, and nothing changes that the model doesn't show. So at any moment I can say what the app believes and how it came to believe it, and from that I can predict what it will do.

# What it's built with

## Decision: Go
The core is Go: a program that mostly schedules and speaks HTTP and JSON, shipped as one static binary with simple tooling. Anthropic and MCP both have official Go SDKs.

### Rejected
- **Rust**: no official Anthropic SDK and a younger MCP one, for speed and memory that don't matter here

## Decision: Genkit for model calls, the official SDK for MCP
Genkit runs the model loop for API keys: one interface across models, and Dotprompt built in, so a prompt is one file. It's a framework at the core, so leaving it would be a rewrite; I accept that. MCP connections skip it and use the official Go SDK directly, so which tools a run may call and what a dry run holds back are decided in my code.

### Rejected
- **LangGraph**: Python and JavaScript only, and made for branching, stateful agents, where a routine is linear
- **An existing agent runtime**: its guardrails are in prompts rather than code, and it's a young dependency to build everything on
- **Genkit's MCP plugin**: the allowlist and the sign-ins would be handled where I can't control them

## Decision: PolyForm Shield as the license
Anyone, a company included, may use, change and share the app for their own work, and build their own app on it. Nobody may sell it or build a competing product from it. So its source is available, but it isn't open source.

### Rejected
- **MIT, Apache or GPL**: anyone could sell it or offer it as a paid service
- **PolyForm Noncommercial**: a company couldn't use it even for its own work

## Decision: a model backend is an API key, or an agent CLI on my plan
Every backend sits behind one interface, a package each, and nothing else knows which one runs. A **provider** is one I've set up, a file of its own: Claude Code, Codex, or a model API. `api` is the backend of every model API, its protocol following its URL, so two of them are two providers on one backend, each with its own key. `claude-code` and `codex` run the agent's own CLI without a window, since a plan's credentials are reserved for its maker's apps and scripting the CLI is the sanctioned way to use a plan. An install that only runs programs has none, and says so once.

No provider is the default. A prompt lists the ones it can run on, and the graph gives it a line to exactly one: the first that's set up and enabled. So one provider alone can affect its status, and where it runs changes only when I change something, never because a provider is down or past its limit.

An agent CLI changes under the app, so what the app asks of it has an implementation per version that broke something, and an app update never forces a CLI update.

### Rejected
- **Only an API key**: whoever has a Claude plan would pay twice
- **The plan's credentials used from the app**: against Anthropic's terms, and blocked
- **A backend per model API**: which API it is belongs to its provider, and isn't another way to run a routine
- **Moving to the next provider when one has a problem or is past its limit**: where a prompt runs, and what its colour means, would depend on what else is wrong at the time
- **One model API, in the config's settings**: choosing another overwrote the last, and servers shared a key
- **A backend of our own for Apple Intelligence**: a Swift helper to build, sign and keep up with Apple's framework, for what apfel already serves over the `api` backend's protocol, with the same small model

## Decision: a native Swift app on macOS, a Go tray and window elsewhere
macOS gets a SwiftUI app, because every cross-platform toolkit loses what makes a menu bar app good there: dependable notification clicks, native menus, little memory. Linux and Windows get a tiny Go tray that runs all day, and a Fyne window that runs only while it's open. Drawing the same screens twice is a deliberate cost, kept low because a frontend holds no logic.

### Rejected
- **One web-based app everywhere** (Tauri, Wails, Electron): a web engine resident all day for an icon and a menu
- **The tray and the window in one process**: the window's graphics stack would stay loaded while no window is open, which is nearly always

## Decision: secrets are kept through the OS's own tools
A desktop's secrets are in its keychain, reached through the OS's own command-line tools, or through Windows' own credential store. A server has no unlocked keyring, so its secrets are in a file only my user can read, as SSH keys are.

### Rejected
- **A keychain library in the core**: C bindings or a dependency tree, for four calls
- **An encrypted file**: its key would sit beside it, which protects nothing more

## Decision: one installer, public GitHub releases, automatic updates
One script, shipped inside every release, installs it, whichever way it got here, so a fix to installing reaches every path. Releases come out several times a day, so the daemon installs them itself, and only a run in progress holds one back.

### Rejected
- **Installing logic per path** (make, the script, the updater, Homebrew): four copies to keep in step
- **Signing releases with a key of my own**, beside their checksums: one more key to keep and rotate, for people who already trust the repository
- **Waiting for a quiet moment to update** (no window open, a fixed hour): it kept updates from installing for days

## Decision: the engine is a Go module other apps import
Another app is a repository of its own that requires the core at a version and gives it a name and templates. Only what an app starts from and the client for the protocol between machines are public, so everything else stays free to change.

### Rejected
- **A fork per app**: every fix merged twice, and copies that drift

## Decision: an app lists its pages in the core, and draws each one twice
An app built on this one says once, in its `autonomator.App`, which pages it adds, which have a row in the menu and which one it opens on. Both windows and the tray read that from the CLI, as they do everything else. Drawing a page is the app's, once in Swift and once in Go, as mine are.

### Rejected
- **Each window listing the pages it draws**: the same list twice, and a tray that would have to ask the window
- **One web page shown everywhere**: the window on Linux and Windows can't show one, and it wouldn't look like the rest

# What it is

## Decision: a blank canvas
The app ships with no routines, templates or integrations, and the engine knows no service. An integration is an MCP server I add, written in any language: a plugin is a folder I add, and none is defined in code. The one tool the app gives a prompt itself is `notify_me`, which is a part of the app and not a plugin.

### Rejected
- **Presets for particular services**: upkeep for services I may not use
- **Plugins written in Go inside the app**: a built-in plugin makes no sense, since a plugin is something I install
- **A plugin protocol of my own**: heavier than MCP, and its plugins would work nowhere else

## Decision: what I write is a file
A prompt is one Dotprompt file; a program, a stream, an app or a plugin is a folder with a description file; a remote or a provider is one file, since it has nothing else to hold. The folder is the list, so the config file holds only the app's settings, and a mistake in one file is that thing's alone. I can edit, compare and share them, and a routine changes without an app update. A routine has one schedule, in its file: the same work on two schedules is two routines, each with its own health and history.

### Rejected
- **Routines in Go code**: every change would be a release
- **A manifest listing them**: a second file to keep in step
- **Plugins and remotes as sections of the config file**: a mistake in one entry left the app with none of them, and a folder put in `plugins/` did nothing

## Decision: an automation is a trigger and an action
The trigger is a stream and an event; the action is a prompt or a program, neither the default. A routine is an automation on the clock, which is a stream like any other, and a hook is one on any other stream's events. So there's one kind of thing, and "routine" and "hook" are only words for people.

### Rejected
- **Routines and hooks as two things**: every command, list and screen existed twice for one machinery
- **Programs as an add-on to prompts**: whether a model does the work is a detail of a routine, not a lesser category

## Decision: an automation can rely on automations
When one automation works on what another supplies, only the supplier knows whether the supply is broken: where the data is kept can't tell that from nothing having happened. So an automation names the ones it relies on, and they're below it on the graph like anything else it needs. Red or paused below means red above, and it doesn't run until that's put right. A paused supply is no supply, as with a stream, and one that failed is none until a run of it succeeds: that it's trying again supplies nothing yet. Lines can't go round in a circle, since nothing in one could ever recover.

### Rejected
- **Leaving it to what they share**: a report would quietly be built on missing data
- **A line that shows data flowing**: the graph has one kind of line, what a thing needs

## Decision: a dataset takes care of itself
Several automations need the same data, so it belongs to none of them: it's a thing of its own, and they rely on it. What fits in it is for its author to say, and it holds everyone to that. The only way anything outside touches it is by listing, reading, writing or deleting a file; everything else it does by itself, as its file says. It knows nothing of who should have written to it: that's what [[#Decision: an automation can rely on automations|relying on an automation]] is for.

A file set aside keeps its time limit: when I say what's on my screen is kept two weeks, that holds wherever it ended up. It makes the dataset yellow, so one stray file doesn't stop everything that uses it. While it's being converted the dataset is red, since nothing can use it, but I'm not told of it: it's no failure, and it can take an hour, so what waits should say why.

A prompt reaches it through a plugin that I write, so that there's a place for my own instructions on reading and writing.

### Rejected
- **A plain folder they agree on**: nothing stops a bad write, and each reader finds out later
- **The format checked by each plugin**: programs and pages would each check it again, or not at all
- **Tools for prompts made from its file**: nowhere to say how to use them well
- **Cleaning up and converting as commands or automations of mine**: its data would depend on something outside it

## Decision: a stream is what produces events
A stream produces events and does nothing else: it isn't the file that describes it. One I install is a program with a description file, polled or live; the ones built into the app are its own code: the clock, the app's own events, and pings from my jobs. The clock an automation hears is dumb: it ticks, and that's all, and whatever hears a tick works out for itself what came due. A hook hears either sort the same way, so a new source of events is always a stream.

Inside the app, a stream is one of three types, by where its news comes from, so none overlaps another:
- An **outside stream** brings in what happens outside the app, polled or pushed. What I ask for by hand comes in on one.
- A **state stream** says that one piece of the state changed. The piece notices it itself, whoever changed it. A state stream may listen to others, to cover more of the state, and then only passes on what it hears.
- A **pipe** is a stream with a hook that feeds it, an [[#Decision: the status is worked out by evaluators|evaluator]].

A **signal** is an event that says only "look again". If one event replaces the last, as with a change to the state, a signal is all there is to send, and two that wait are one. If each counts, as with a tick of a schedule or a message, the event says what happened.

The app's own events, which my automations can hear, are an outside stream: what the app has told me is outside it by then, and the stream follows it as my phone does.

A hook can say when it expects its events, so that silence becomes an event too.

### Rejected
- **A "source" that streams are one kind of**: a stream is the source
- **A stream inside each hook**: two hooks on one calendar would poll it twice, and could disagree
- **The app's own events as a template to install**: something to install and trust, for what the app already holds
- **Types by how the news arrives**, polled, pushed or signal: they overlap, so a stream could be two at once
- **The writer as the source of state changes**: a stream of the state should see that it changed, without knowing who changed it
- **One stream for every state change**: whoever listens has to be told which part changed, and the events differ though all anyone needs is to look

## Decision: a run replaces the earlier ones, or stands alone
What tells a sign-in refresh from a timesheet is what a run covers: the same state each time, or a result of its own. I say which on the automation, and the rest follows. Only runs that stand alone leave gaps, and gaps are yellow, not red: nothing is broken now, there's a hole to fill when I have time.

### Rejected
- **A catch-up switch**: it names a consequence, not what the runs are
- **Red until caught up**: a week of red for one missed day would hide what's failing

## Decision: every failure fails the run
Success means the routine did its job, not that nothing crashed, so what happened counts for more than what the model says. Each prompt also says what done means and the only cases in which there was nothing to do, because a model once read an empty answer as "nothing today".

### Rejected
- **Trusting the model's final text**: it can say it posted when the post was refused
- **A second model judging the first**: double the calls, and one more model's judgement

## Decision: judgement over rules, and only I write memories
What a routine writes is left to the model. A mistake that keeps coming back is fixed in its prompt, or with a memory: a line that I write and the routine only reads.

### Rejected
- **Code that checks the output**: each routine would have to declare its rules
- **Routines writing their own memories**: rules would pile up that I never chose

## Decision: trust is the gate
Claude may add an automation as I may, because nothing runs for real until I've reviewed what it can reach. One yes covers a thing and all it depends on, so what I turned on can run. A program runs from the app's own copy, held to its checksum, so rebuilding or swapping mine changes nothing until I say so. A plugin is trusted too, since a local one's command runs here: adding one by command trusts it, as adding it already runs it, and a folder put there by hand waits for my yes. A remote needs none: what it names runs on the other machine, over my own SSH setup.

### Rejected
- **Trusting what ran before trust existed**: it may be something I never reviewed
- **Refusing what Claude adds**: the review already covers it, so the refusal only cost a trip to the terminal
- **A review for each thing a hook needs**: a hook I'd turned on would still not run

## Decision: guardrails are in code, not in the prompt
What a model may call, and what a dry run holds back, is decided where the tools are called, so nothing a model reads or writes can get around it. An event's data comes from outside, so a prompt gets it marked as data. A program can't be held back from outside, so its dry run is its own, and running it at all takes trust.

### Rejected
- **Instructions to the model**: one email could rewrite them
- **No write tools for hooks**: replying to an email is a hook's job; the review warns me instead

# How it's put together

## Decision: one daemon holds the app, and commands ask it
One long-running process does everything: the schedules, the streams, every run, the state and the judging. The OS only starts it at login and keeps it alive. A command asks it over a local socket and prints the answer. If the daemon is down the app is down: a command says so and does nothing.

### Rejected
- **The OS's own schedulers**: a job per routine to rewrite on each change, and nothing to say one was missed
- **A process for each kind of work**: locks and files between processes to keep apart what one process holds in memory
- **Commands that judge or act while the daemon is down**: a second judge and a second writer; if something is wrong with the daemon, nothing judges for itself

## Decision: the CLI is the API, and frontends depend on nothing else
The menu bar app, the tray and the window act only by running `autono` commands and show what they print. They compute nothing: colours, words, order and what a click opens come from the core. Their types and a typed client for every command are generated from the Go code, so nothing drifts.

### Rejected
- **Frontends reading the app's files**: a second interface, tied to where the core keeps things
- **Words and rules in each frontend**: three copies, and they did drift
- **Screens limited to the commands a view offers**: a view is for structured data; the typed client is the API

## Decision: Claude is a frontend
People make automations by talking to Claude, so the daemon serves the app over MCP, one server for every session. Only the commands used most are tools; Claude runs the rest as the CLI, in its shell. Routines don't get this server: it's the app's interface, not one of their plugins.

### Rejected
- **Every command as a tool**: about 25,000 tokens in every session, mostly for tools never called
- **A server process per session**: about 30 MB each, for what the daemon already holds

## Decision: the app is its graph
Everything the app knows of is a node: each automation, stream, plugin, sign-in, permission and remote, and each part of the app that can fail. What a node depends on is **below** it. One graph answers every question: the status, what may run, what a yes trusts. The daemon's own work belongs to those nodes, so whatever can fail shows up in the status, on the thing it's about.

A dependency is the thing itself: a stream's permission is the permission's node. What runs code says what it needs, and a prompt needs what its plugins need, so a missing permission shows before the first run.

Only the app decides what exists, and it writes that down. The **desired graph** is what should exist and the lines between, all by name. The **real graph** is the nodes themselves, each with lines straight to the nodes it needs, and it's what everything else reads. Only what's desired goes by name: what the app holds about how things are points at the node itself. One controller keeps the desired graph to what each thing says: the data folder names what my files name, any thing what it needs, and itself while it still holds something of its own. Another makes the real graph match, and no other code makes a node. Both sides are inside the app, so this is an **internal control loop**: controllers alone, with no sensor or actuator. There are cheaper ways to do it. I want this one because with the desired graph written down, a shortcut is easy to spot.

At first there's only the app, with all its main loop needs to work. Starting up is copying its **boot graph**, the parts it can't do without, onto the desired graph; the data folder is one of them, and the rest follows from what it holds. While the graph is behind a change, everything but reading waits for it, so nothing acts on old lines. What can't be read isn't gone: a failed read takes nothing off the graph. Existing isn't being relied on: what's below a thing is still only what it needs.

### Rejected
- **A status tree beside a dependency graph**: two structures with the same edges, one step from drifting apart
- **Whatever finds a thing makes its node** (the step that reads my files, a command, a run that installs an app): as many ways to exist as places that look, each with its own idea of when a thing goes
- **Working out what should exist each time, and storing nothing**: nothing to keep in step with my files, but nothing to hold a shortcut up against either
- **What names a thing relying on it**: an unused plugin that's broken would turn the app red
- **Work beside the graph** (a timer, a watcher, a loop of its own): it fails without anyone seeing
- **Finding out at the first run**: green until a hook fires, days later, and then a failure that names the wrong thing

## Decision: a node, a hook and an installation are three things
A **node** is a thing in the graph, something that can break. A **hook**, inside the app, is only what runs: an action and its triggers. Everything the app does in reaction to something is a hook; a node owns hooks, and is never one. An **installation** is only how a thing got here: its file, and whether I trust it. The app's own hooks, its sensors, controllers, actuators, evaluators and reporters, belong to the things they check, keep in line or tell about, and a stream that only one thing reads belongs to that thing: neither is a node, and what goes wrong with one is a problem of its thing. An automation is an installed node that owns one hook, its automator; a stream doesn't know whether it was installed. Binding any two of these together made every built-in thing pretend to have a file.

### Rejected
- **A hook that is a node**: a node can be broken and depended on; a hook is how something runs
- **A node for each of the app's own hooks and streams**: most of a fresh install's graph existed only to carry one, and a failure showed on the check, not on the thing checked
- **A kind on every node**: what kind a thing is matters only to whoever draws it, so it's worked out where it's drawn

## Decision: each piece of state has one home
**State** is whatever the app remembers past the execution of a flow, what's running now included, and it's held by a thing in the graph, so it can be seen, and what depends on it hears it change. What the app writes and never reads back, such as its own log, isn't state. Each sort has one home, so nothing is told twice and nothing in memory grows without a bound:
- **What's bounded** (trust, a pause, a sign-in that works) is in memory, on the node it describes; the copy on disk is only for a restart, and holds only what a start couldn't rebuild from a log or learn again by itself
- **What grows with every event** (runs, notifications, what a stream gave) is a log, so it's on disk and the disk is the truth: what the log can answer is asked of the log, and only what's asked for is read. An automation's runs are its **history**, a thing of its own: the dispatcher writes a run's line there before it starts, and how it went when it ends. Its gaps are the lines there that didn't work, and only which of them I dismissed or asked to catch up on is the automation's own, as is since when it's on. What's queued and running is the dispatcher's, in memory only: a time that should have run and is neither there nor in the history was missed, and an actuator on the automation runs it, after a crash too. An event that waits when the app stops is lost
- **A log only says what happened.** It's never changed to make the app do something: what the app needs to know, it asks the log
- **What I wrote** is a file, and it stays as I wrote it: its thing takes it in and puts what it says on its own node, whole, and nothing else reads it. The data folder only passes on which files are there and when each last changed; which files a thing is made of is its kind's to say, and a plugin's are its `plugin.yaml` and the code that names

### Rejected
- **Everything in memory**: what I wanted first; a log grows forever
- **A to-do list for each automation**: it worked out what the triggers and their streams already say, and kept what the stream, the dispatcher and the history already know. What I wrote in the file ended up on the list's hook instead of the automation's
- **Gaps kept beside the history**: the history already says what didn't work, so the two could disagree, and a crash between writing one and the other loses a gap
- **A queue saved on disk**: a missed time can be worked out without it, and an event still waiting when the app closes may be lost
- **Missed runs as another trigger of the automator**: what was missed is worked out from state, and an automator hears only the outside
- **Everything read from disk when asked**: storage in the middle of every question
- **A copy on disk of everything in memory**: what a log already says is recorded twice, and times that change constantly rewrite a file all day for a restart that doesn't need them
- **A file read through a cache whenever it's asked about**: the struct doesn't say what the thing is, and every reader goes through a function
- **A database**: a dependency, and records I couldn't open in an editor, for what files already do
- **One step taking in every file that changed, as one change**: cheaper when many files change at once, but it writes the nodes of things that aren't its own

## Decision: my file is what I want, and a run is what's happening
What I install is where the app has a wanted state and a current one. My file is what I want, and its thing's node says the same the moment the file changes. A run keeps the definition it started with, so an edit never reaches a run that's going, and the list says when a run is on the version before my edit. Trust is a comparison: what the file says now against what I approved. What the app knows about a thing (my trust, a pause, my settings for it, its memories, what it heard) is the thing's own state, kept apart from my file, in one place, and found by the thing's name alone. The app's own state has no wanted side: it's saved only so a restart loses nothing.

### Rejected
- **Holding an edit back until the run ends**: a second place for the waiting edit, and a node that says what my file no longer does
- **Comparing the file with the node when asked**: two ways to know what a thing is
- **Trust as a flag an edit clears**: a missed edit leaves it set, and editing back to what I trusted wouldn't restore it
- **An automation's settings in the config file, its memories in files of their own, each found by what triggers it**: one thing's state spread over places that are the app's, and left behind when its trigger changed

## Decision: only the writer writes
Whatever runs hands over what should change, and **the writer** applies the changes one at a time, as a database commits. Writing one of my files is a change like any other. So there's one place where state changes, and each change knows whose it is: a hook that changes another thing's state is refused. It tells nobody: each piece of state notices its own change, and that triggers everything else.

A command does what I'd do by hand. What I could change by editing a file, a command changes by having the daemon write that file and nothing else; the app then takes it in exactly as it takes in my own edit, and the command answers once the change is in effect: the graph is as it should be, and the app has tried what follows from it, such as opening an app. If what follows fails, the command has still succeeded, and the status shows the problem. It doesn't wait forever for what hangs. Reading never waits. So what a file says has one way in, and a thing behaves the same however it arrived. What no file says (trust, a pause, an acknowledgement, a memory, a setting of one automation) a command changes on the thing.

### Rejected
- **Actions writing onto nodes themselves**: only a careful reviewer would hold who may write what
- **Commands writing files and telling the daemon**: two writers, and changes made while nothing watches
- **A command that writes the file and the node together**: two ways in that drift apart: an automation made by command started paused, and the same file dropped in the folder didn't

## Decision: the app works by control loops
The app has one **main loop**. Every event goes through the **sequencer**, and only it starts a hook. A stream says what happened and knows nothing of who listens: the sequencer holds who's subscribed to what, and hands the event to each of them, whose trigger says whether its hook wants it. It decides when and in which order, never whether: a hook waits until what it reads has settled, gets its events one at a time, and the same event never waits twice. The action returns a mutation, which the writer applies and which is an event again, a **job**, which the dispatcher queues and runs, or events, which go straight onto the pipe it feeds. An event is information about something that happened, and never a request. When I run something by hand or catch up, that's an event too, on a stream that stands for me. There are two kinds of work on it. My automations are my own work, run when their trigger fires: an event and then an action, with nothing held at a value. Control loops are the app's: they keep it and its world as I asked. A control loop keeps a desired state and a current state apart, and works to make the current match the desired. The app has its own, my settings against what's actually so, and each thing I install has its own, its file against what the app holds for it. The truth of what I want is in my files and settings, and the app holds it in memory beside how things are: a loop compares the two there, so the gap lasts for as long as the world differs from what I asked for.

Three kinds of element make up a loop, each belonging to the one thing it tends: a **sensor** reads how things are outside and writes state, a **controller** reads state and writes state, whether that's what I want or how things are, and an **actuator** changes the outside to match. An element changes only the thing it tends, except the app's own controllers, which may change any thing: building the graph is their work. What one thing does to another is a trigger: its change triggers an element of the other, which changes itself. So every relation between things is declared, the drawing of the loops shows all of them, and the graph can be believed. The rule is the control loops': my commands and the runs of my automations are the system's inputs. Every loop closes: the app closes it with an actuator, or the node judges itself and shows me the gap in the status, and I close it. A gap that's wholly inside the state, a log over its cap or a graph that isn't as desired, controllers close by themselves. A **reporter** stands outside the loop: it tells whoever follows what changed, and a controller writes down what I'm told of. This is control theory's loop, reached by another road.

Every hook has one flow: one kind of thing that can trigger it, and one kind its action returns, and it can't get around either. A sensor hears the outside and returns a mutation, a controller hears a state change or a pipe and returns a mutation, an actuator hears a state change and returns a job, an automator, the hook that drives an automation, hears the outside and returns a job, and a reporter hears a pipe and returns a job. A pipe is inside, as it's worked out from state. [[#Decision: the status is worked out by evaluators|Pipes]] sit between state and what's shown of it. The evaluator that feeds a pipe hears state changes or other pipes, and returns events that go out on it. So any part of the app's work can be explained by which flow it is, and an actuator can trigger itself only through what its job changed. What a hook reads along the way is looser. The clock is outside: I can change it and the app can't. A state stream's signal is all an actuator hears, and all a controller does but for pipes, since each has to act on how things are now, and looks for itself.

An actuator knows nothing of sensors. It makes its change outside and ends, and no job sends an event, a run included: whether it worked is a sensor's to see, as that's how the app sees any change outside. What a sensor doesn't see in time is missed. That's a limit of the sensor, and the cure is a better one, which looks more often or is told.

### Rejected
- **A dispatcher between a trigger and its action**: then the trigger doesn't trigger anything, and what I wrote in a file isn't what sets my automation off. The sequencer comes before the trigger
- **Streams that keep their own subscribers**: who listens to what was kept in several places, and nothing could put them all in order
- **Running a hook by name**: then what sets it off isn't among its triggers, and no drawing of them shows it
- **A trigger that remembers what its hook has seen**: that belongs in the sequencer, or nowhere
- **The sequencer grouping events that differ**: only the dispatcher groups, and what it groups is jobs
- **Chores, keepers, janitors**: names for whatever is left over, where any work fits and nothing is explained
- **An actuator that also writes state**: what it did would trigger it again; if it has something to record, that part is a controller's
- **Any other element that writes another thing**, even one that says which: a relation the graph doesn't show, held only by review
- **A sensor that a change in the state also triggers**: it looks again sooner after I edit a file, but a flow that doesn't say what triggers a hook says nothing
- **The clock as state**: a sensor would be triggered by state, and a controller by time alone
- **A job that says what it did**: two sources for one fact, and an actuator tied to whatever hears it
- **An evaluator's output going through the sequencer to its pipe**: every other stream is fed straight from its source
- **A poller as a type of hook**: it reads the outside and returns a mutation, so it's a sensor. A new type is for a new flow
- **Counting runs and stopping past a limit**: it lets the loop happen first

## Decision: whatever is wrong is a problem on the thing that's broken
A **problem** says what's wrong and what fixes it, and sits on the node that's broken, once, however many things need that node. Setup, the health check and the status all read the same problems, so if something matters to one of them and not to the others, that's a bug. Problems are always worked out from the state, so none can be left over.

### Rejected
- **Setup, doctor and health as models of their own**: they disagreed, and hand-written rules kept one fact from being told three times
- **A kind on each problem**: every reader would branch on it, which is the separate models again
- **A stored list of problems**: a missed clear leaves one there forever

## Decision: a node's verdict is about itself, its status includes what's below
A node judges only itself: its **verdict** is its own problems. Its **status** is that verdict combined with the statuses below it, so the app can have nothing wrong with it and be red because of a sign-in three levels down. The combining is one function, the same for every thing, and no verdict reads another node. `status` is that tree and nothing else: lists and counts belong to other commands.

### Rejected
- **Each kind of thing combining in its own way**: the same rule written many times, and two things that disagree on what red means
- **`status` as the frontends' whole picture**: it became a second copy of what other commands own
- **A parallel verdict shown to readers**: two colours for one node, and a reader who has to choose
- **A second relation, for what's relied on without its problems coming up**: everything below acts the same, the model backend below each prompt included; how crowded a drawing gets is the edge's to deal with
- **A setup object that reads the graph and makes its own problems**: a second judge of the same facts; a setup problem is the problem of the thing that isn't set up

## Decision: the status is worked out by evaluators
Inputs go into a **pipe**, its **evaluator** turns them into one **output** with a function, and the output goes out on the pipe to whoever listens. Its inputs are pieces of state and other pipes' outputs, so the status is a tree of pipes, from the state at the bottom to what a watch shows at the top. A change goes up only through what it touches, and stops where an output comes out the same.

Its list of triggers is written by hand, and it's the one place that says what it depends on: its function is given exactly those. So what makes any part of the status what it is can be read from the lists, and drawn. The controller that keeps every hook's subscriptions subscribes them too, from their triggers.

Everything else that's followed (the lists, notifications, setup, usage, how an update is going) comes from evaluators too, and all of it goes the same way to whoever follows. What's only asked for once stays a plain function.

`status` doesn't wait for a push: it calls the same functions, down to the state. A watch only shows what it's pushed, so it can be a moment behind, about a second at most. After a start both are grey until everything has been heard once: the app doesn't say all is well before it has looked. When an evaluator fails there's no status, as what the status is made of can't be a problem on it.

The app remembers the last few changes that went through its evaluators, as state on its own node, so they can be shown. Each change carries its own record through the evaluators, so two at the same time are shown apart, except that an evaluator that took in both at once counts for both. No evaluator may listen to that state, or it would go round without end.

### Rejected
- **Working out the whole status at every change**: simple, but every change costs as much as everything I've installed
- **One stream that all evaluators push to and hear**: what each one hears is hidden in how the stream sorts it
- **Working out what a function depends on by watching what it reads**: the list is no longer written anywhere
- **An evaluator that waits until all its inputs are in**: one slow input holds up the rest
- **One record beside the main loop for whatever is going through**: changes at the same time became one

## Decision: what the colours mean
Red means something can't do its job, so it's shown before a run fails and not after, and I can fix it first. Yellow means something wants me and nothing is broken, so red never hides behind something to read. What each covers is in [[Spec/Requirements/Functional/Functional Requirements#Status|Status]].

So red alone says whether an automation runs: while anything below it is red, it doesn't. That's one rule for every kind of thing, and the colour I see is the reason I'm given.

### Rejected
- **Marking which problems stop a run**: a second answer beside the colour, and runs that started over something red
- **Red for what waits on me**: a real failure would look the same
- **A paused stream as grey**: what hears it can't do its job, and each link would have to say whether grey matters across it

## Decision: the edge is views only
The words people see, the views the frontends draw from and the commands they're offered live in one layer, **the edge** of the core, and the rest of the core knows no wording. Reading and writing my files isn't the edge's: that sits beside each thing.

### Rejected
- **Wording throughout the core**: "routine" and "hook" leaked into logic that knows only automations
- **Files parsed at the edge**: it became a second home for what each thing is

## Decision: migrations convert once
What an earlier version left behind is converted to today's shape once, in one place, so the rest of the code knows only today's. A version that meets data from a newer one leaves it alone, since it can't tell what it would break.

### Rejected
- **Reading old shapes wherever data is read**: every reader would carry every past version
- **Undoing a migration for a downgrade**: a version can't know what a later one will do

## Decision: what differs by OS stays behind one layer
What differs by OS is in files of its own, in the core as in the scripts that build it, so what a new OS needs is a list, not a search. I work on macOS and Linux, and every command I use to build works the same on both.

### Rejected
- **A condition wherever something differs**: scattered, and nothing says what a new OS needs
- **A container for all development**: the macOS app needs a Mac, and installing means installing on the machine itself

## Decision: notifying is a plain tool, and what waits is on what asked
`notify_me` sends what it's told and remembers what it sent; it doesn't know what acknowledging means. That a notification waits for me is a fact about the routine that asked, so it's kept there. What the app tells me by itself is about things turning red and recovering, not about runs.

### Rejected
- **An inbox that holds all of it**: one node keeping three others' facts
- **A notification per failed run**: the same news again and again, and nothing about what breaks between runs
- **A separate app for notifications**: a second process to keep alive and judge

## Decision: the core draws the graph view
The core lays the graph out and the frontends only draw it, so a colour or a line is never worked out twice, and every frontend, the relay included, shows the same drawing. It grows outwards from the app, what a thing needs a ring further out than the thing, so it shows which way a dependency goes. The control loops are laid out by the core the same way, from what each element declares in code: its thing, its kind and what triggers it. So it shows nothing the code doesn't say, and a loop that nothing closes shows as open. The evaluators are drawn from their triggers in the same way, and the core works out how each change plays through them too. So are the automations, from their hooks' triggers and the dispatcher's jobs. Only the main loop is a fixed picture: it's there to explain the idea, so it's simpler than the code. It shows an evaluator's events going back through the sequencer, when they go straight onto their pipe.

### Rejected
- **Rows, top to bottom**: the first row is dozens of things wide
- **A layout that settles by itself**: different every time, and it doesn't show which way a dependency goes
- **Frontends hiding things themselves**: gaps where they were, and a frontend that computes

# More than one machine

## Decision: machines reach each other over SSH, by running the CLI there
A remote is `autono serve` run over `ssh`. My SSH config, keys and network already work, a key can be limited to that one command, and there are no accounts, certificates or ports to add.

### Rejected
- **A network API of its own**: accounts, encryption and an open port, for what SSH already does
- **An SSH library**: my config, agent and known hosts would each have to be done again

## Decision: a remote is reached only through its protocol
A remote keeps its own state and judges its own tree. My desktop hears what it publishes, asks it a question, or sends it a change to apply, and never reaches into it. Nothing of it is saved here, so there's one truth about each core, and it's on that core.

### Rejected
- **Copying a remote's state**: a second truth to keep in step
- **Changing a remote's definitions from here**: more protocol than anything needs today
- **Working around an older peer**: every install updates itself, so the wait is short

## Decision: the network between my machines is mine
The app can't tell a private network from the open internet, so it doesn't try. It keeps closed what's within its reach, listening on nothing beyond the machine unless I say so, and leaves the rest to me.

### Rejected
- **Listening beyond the machine for a job's pings**: a new way in, when getting them here is a tunnel I can make

## Decision: the relay is an app of its own, and only reads
The relay is the one part my phone can reach, so it's the likeliest to be attacked. It's kept apart from every core, and what it may do is decided by the cores and not by itself: taken over, it can show what it already showed and nothing more. It has a sign-in of its own, because one mistake in the network shouldn't open it.

### Rejected
- **Built into a core**: whoever took it over would have the core
- **Relying on the network alone to keep people out**: one open port would show everything
- **Acting from the phone**: it would need a key that can do more than read
