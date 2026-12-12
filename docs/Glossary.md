Back to [[Home]]. See also: [[Spec/Technical Decisions|Technical Decisions]].

The terms the code and the docs use, each defined as the code has it.

## What runs
- **Routine**: a hook on the built-in [[#^clock|clock]]: its trigger is a schedule, its action an LLM prompt or, for a [[#^program|program]], an executable. ^routine
- **Program**: a routine that runs an executable rather than a model (`programs.Program`); hooks and streams run programs too. ^program
- **Hook**: a prompt or program run on a stream's events. In the engine everything that runs is an `engine.Hook`: a [[#^trigger|trigger]] and an [[#^action|action]], on or paused. ^hook
- **Trigger**: when a hook runs: the [[#^clock|clock]] and a schedule (`onSchedule`), or a [[#^stream|stream]] and an event filter (`onEvents`); it turns events into [[#^occurrence|occurrences]] and decides whether waiting ones batch. ^trigger
- **Action**: what a hook runs: an LLM prompt (`llmRoutine`) or a program. ^action
- **Run**: carrying out an [[#^occurrence|occurrence]] with a hook's action (`App.Run`), after checking its [[#^dependency|dependencies]]; recorded with an outcome: `success`, `failed`, `skipped`, `missed`, `needs-reauth` or `stopped`. A stop request stops every run of the hook already waiting. ^run

## Where it comes from
- **Stream**: a program that prints events, in `streams/` with a `stream.yaml`; **poll** ones are asked for what's new, **live** ones push. "Watcher" is its former name. ^stream
- **External app**: software outside autono that installations need running or held closed (a desktop app, a daemon, a service): an `apps/` folder with `app.yaml`, its process and the scripts that open and quit it, trusted once. ^external-app
- **App dependency**: an installation's need for an [[#^external-app|external app]] running, or a [[#^hold|hold]] on it: `needs` or `holds` in its file or its plugin's. What needs an app has it opened before it runs. ^app-dependency
- **Hold**: a run's claim on an [[#^external-app|external app]] closed: the first hold quits it and the last reopens it if it was running; meanwhile runs that need it wait. ^hold
- **Clock**: the built-in stream that turns schedules into occurrences (`engine/internal/clock`). ^clock
- **Event**: something a stream emitted: **observed** (printed by a stream) or **synthetic** (a time the clock computed). ^event
- **Occurrence**: a hook's batch of events, named by its latest: **actual** (to run) or **expected** (for next runs, gaps, backfill and catch-up). ^occurrence
- **Origin**: how an occurrence came: `event`, `manual`, `catch-up` or `backfill`; a clock event is stored as `schedule`. ^origin

## When it runs
- **Pipeline**: the daemon's path from the clock and streams to the dispatcher: it offers each event to the hooks listening, admits it (staleness, rate, loop pause) and records what's missed. ^pipeline
- **Dispatcher**: the daemon's one run queue: a hook never overlaps itself, waiting occurrences batch or queue (up to 50), and queued runs go one at a time, soonest-stale first. ^dispatcher
- **Staleness**: how late an occurrence may still run, after its scheduled time or its event's. ^staleness
- **Missed**: an occurrence taken on and not run (stale, over the rate, too many waiting, or the daemon stopped), recorded once. ^missed
- **Gap**: an occurrence of a hook whose runs stand alone, within its catch-up window, with no successful run and not dismissed. ^gap
- **Catch-up**: running a hook's gaps, oldest first, each as of its own time. ^catch-up
- **Backfill**: occurrences added for times a routine never had; gaps until each succeeds or is dismissed. ^backfill

## Whether it may run
- **Dependency**: something that must hold before a run (`engine.Dependency`): an OS **permission** (requested through the scheduler), a **sign-in** (made with `auth login`; without it a run ends `needs-reauth`) or a hook's stream. Whatever depends on things, every installation and hook, is a **dependent**, and a hook also depends on what its plugins and stream depend on. Before a run, an unmet one fails it with its fix. ^dependency
- **Trust**: my approval of an installation (`trust.Approval`): what it can reach, its program, its trigger, its permissions and the apps it holds closed; a change makes it untrusted again. ^trust
- **Problem**: one reason a hook can't run, with its fix (`problem.Problem`): untrusted, an unmet dependency, an app it needs, or its own (model, folder). One a run can't even try takes it off the clock; a sign-in's is shown and the run ends `needs-reauth`. ^problem

## How it's built
- **Installation**: anything I've installed and control: a routine, program, hook, stream or [[#^external-app|external app]] (`engine.Installation`), each kept by an `engine.Store`. ^installation
- **LLM backend**: what runs a prompt (`llm.backend`): `claude-code`, `codex`, `api` or `none`. ^llm-backend
- **MCP client**: connecting to MCP servers, calling their tools and OAuth sign-ins (`internal/mcp`). ^mcp-client
- **Plugin**: an MCP server a routine can use: one the app ships (`pluginapi.Plugin`) or one added in `mcpServers`. ^plugin
- **Concept**: a named part of the engine's or the CLI's package, owning its files (`concepts.txt`); `make coupling` reports cycles between them. ^concept
