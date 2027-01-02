Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Spec/Technical Decisions|Technical Decisions]].

The words the spec and the app use, and what each means here.

## What I set up
- **Automation**: a prompt or a program I add, and what sets it off. A **routine** runs on a schedule, or only by hand; a **hook** runs on a stream's events
- **Prompt**: a file saying what a model should do, and the tools it may use
- **Program**: an executable and a file describing it, run with no model
- **Stream**: what prints events: a program I install, polled or live, or one built into the app
- **App**, as something an automation needs: software outside autono, with scripts that say whether it's running, open it and quit it. "The app" is Autonomator itself
- **Plugin**: an MCP server I add for prompts to use. An **account** is the same plugin again, signed in as someone else
- **Dataset**: files that several automations share, each in a format I set
- **Template**: an automation, a stream, an app, a plugin or a dataset to install a copy of, with what it needs
- **Sign-in**: anything that has secrets of its own, by its name: a provider, a plugin, a program or a stream
- **Model backend**: what runs prompts: Claude Code, a model API or Codex
- **Provider**: a model backend I've set up, by its name: `claude-code`, `codex`, or a model API of mine such as `ollama`
- **Memory**: a short, lasting rule I give one prompt, or all of them
- **Trust**: my approval of what a thing can reach or run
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
- **Gap**: for an automation whose runs stand alone, an occurrence no run succeeded at and I haven't dismissed
- **Catch-up**: running gaps, oldest first, each as of its own time
- **Backfill**: giving a routine occurrences it never had, as gaps to catch up
- **Dismiss**: count a gap as done without running it, or a stream's failure as seen
- **Dry run**: a run whose writes are held back
- **Ping**: a request a job of mine makes to a hook's own URL, to say that it ran or failed

## How things are
- **Problem**: one thing wrong now, with its fix
- **Status**: how a thing is, everything it needs included
- **Red, yellow, green, grey**: `error`, `attention`, `ok` and `none` in the CLI's output
- **Waiting**: a notification that asked to be acknowledged, until I do
- **Held closed**: an app kept shut while a program that needs it shut runs

## The parts
- **Core**: the engine, its daemon and the CLI. A **desktop** is a core with its UI, a **server** one without
- **Daemon**: the core's one long-lived process. It runs everything, holds the state and answers commands
- **Frontend**: what shows the core to me over its CLI: the menu bar app, the tray and its window, and Claude
- **Remote**: another core mine connects to over SSH
- **Serve protocol**: how one core, or the relay, talks to another: what `autono serve` speaks
- **Relay**: an app of its own that shows my cores on my phone

## How the app is built
The decisions define these, each where it says why:
- **Node**, **below**, **desired graph**, **real graph**, **boot graph**, **internal control loop**: [[Spec/Technical Decisions#Decision: the app is its graph|the app is its graph]]
- **Hook** (inside the app), **installation**: [[Spec/Technical Decisions#Decision: a node, a hook and an installation are three things|three things]]
- **State**: [[Spec/Technical Decisions#Decision: each piece of state has one home|where state lives]]
- **The writer**: [[Spec/Technical Decisions#Decision: only the writer writes|only the writer writes]]
- **Main loop**, **sequencer**, **job**, **control loop**, **desired** and **current state**, **sensor**, **controller**, **actuator**, **reporter**, **flow**: [[Spec/Technical Decisions#Decision: the app works by control loops|the app works by control loops]]
- **Outside stream**, **state stream**, **pipe**, **signal**: [[Spec/Technical Decisions#Decision: a stream is what produces events|a stream is what produces events]]
- **Evaluator**, **output**: [[Spec/Technical Decisions#Decision: the status is worked out by evaluators|the status is worked out by evaluators]]
- **Verdict**: [[Spec/Technical Decisions#Decision: a node's verdict is about itself, its status includes what's below|verdict and status]]
- **The edge**: [[Spec/Technical Decisions#Decision: the edge is views only|the edge is views only]]
