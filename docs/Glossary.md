Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Spec/Technical Decisions|Technical Decisions]].

The words the spec and the app use, and what each means here.

## What I set up
- **Automation**: a prompt or a program I add, and what sets it off. A **routine** runs on a schedule, or only by hand; a **hook** runs on a stream's events
- **Prompt**: a file saying what a model should do, and the tools it may use
- **Program**: an executable and a file describing it, run with no model
- **Stream**: what prints events: a program I install, polled or live, or one built into the app
- **App**, as something an automation needs: software outside autono, with scripts that say whether it's running, open it and quit it. "The app" is Autonomator itself
- **Plugin**: an MCP server I add for prompts to use. An **account** is the same plugin again, signed in as someone else
- **Template**: an automation, a stream or an app to install a copy of
- **Sign-in**: anything that has secrets of its own, by its name: a model backend, a plugin, a program or a stream
- **Model backend**: what runs prompts: Claude Code, a model API, Codex, or none
- **Memory**: a short, lasting rule I give one prompt, or all of them
- **Trust**: my approval of what a thing can reach or run. It ends when that changes
- **Setup**: what only I can do before the app can do its job: choose a backend, sign in, grant a permission, trust something new

## When things run
- **Event**: one thing a stream printed
- **Occurrence**: one time an automation is due: a scheduled time, an event it got (or several, taken in a batch), or a time I backfilled
- **Run**: carrying out an occurrence. Its **outcome** is how it ended
- **Outcome contract**: what a prompt says done means, and its only cases of nothing to do
- **Staleness**: how late an occurrence may still run
- **Rate**: how many runs a hook may start in an hour
- **Missed**: due, and not run
- **Replace the last, or stand alone**: whether only an automation's latest run counts, or each one does
- **Gap**: for an automation whose runs stand alone, an occurrence no run succeeded at and I haven't dismissed. The **catch-up window** is how far back one counts
- **Catch-up**: running gaps, oldest first, each as of its own time
- **Backfill**: giving a routine occurrences it never had, as gaps to catch up
- **Dismiss**: count a gap as done without running it, or a failure as seen
- **Dry run**: a run whose writes are held back
- **Ping**: a request a job of mine makes to a hook's own URL, to say that it ran or failed

## How things are
- **Problem**: one thing wrong now, on the thing that's broken, with its fix
- **Verdict**: what a thing judges of itself: its own problems
- **Status**: a thing's verdict and the statuses of what's below it. The app's is the whole tree
- **Red, yellow, green, grey**: `error`, `attention`, `ok` and `none` in the CLI's output
- **Waiting**: a notification that asked to be acknowledged, until I do
- **Held closed**: an app kept shut while a program that needs it shut runs

## The parts
- **Core**: the engine, its daemon and the CLI. A **desktop** is a core with its UI, a **server** one without
- **Daemon**: the core's one long-lived process. It runs everything, holds the state and answers commands
- **Frontend**: what shows the core to me over its CLI: the menu bar app, the tray and its window, and Claude
- **Remote**: another core mine connects to over SSH
- **Serve protocol**: how one core, or the relay, talks to another: what `autono serve` speaks
- **Relay**: an app of its own that shows my cores on my phone, and only reads

## How the app is built
- **Node**: a thing in the app's graph: an automation, a stream, a plugin, a sign-in, a permission, a remote, or a part of the app that can fail. What it depends on is **below** it
- **Hook**, inside the app: only what runs, a **trigger** and an **action**. An automation of either kind owns one, and so does each of the app's own components
- **Installation**: how a thing got here: its file, and whether I trust it
- **State**: how things are now. A **fact** is in memory, a **log** is in an **archive** on disk, and a **file** is what I wrote
- **The loop**: the one place that changes state
- **Component**: a part of the app that does its own work, of one of four kinds. A **sensor** reads the outside and writes state; a **controller** reads state and writes state; an **actuator** changes the outside to match state; a **reporter** reads the status and tells me
- **Edge**: the layer that holds the words people see and the views frontends show
- **Migration**: converting, once, what an earlier version left
