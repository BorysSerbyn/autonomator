Back to [[Home]]. See also: [[Spec/Technical Decisions|Technical Decisions]].

The terms the code and the docs use, each defined as the code has it.

## What runs
- **Routine**: a hook on the built-in [[#^clock|clock]]: its trigger is its schedule, its action an LLM prompt (`routines.Routine`) or, for a [[#^program|program]], an executable. ^routine
- **Program**: a routine whose action runs an executable rather than a model (`programs.Program`, kind `program`). Hooks and streams run programs too (`programs.KindHook`, `programs.KindStream`). ^program
- **Hook**: a prompt or program run on a stream's events (`hooks.Hook`, `on: {stream: …}`). In the engine, everything that runs is an `engine.Hook`: a [[#^trigger|trigger]] and an [[#^action|action]], enabled or paused, which it hands out; it has no verbs (running it is [[#^run|runs']]). `Hook.IsHook` says whether it's one a stream starts. ^hook
- **Trigger**: a hook's stream and condition (the unexported `trigger` in `engine/trigger.go`): the [[#^clock|clock]] and a schedule (`onSchedule`), or a [[#^stream|stream]] and an event filter (`onEvents`). It holds its stream as a part (`eventStream`) and asks it about replaying, health, permissions and pausing; it turns an event into an [[#^occurrence|occurrence]], and its condition decides whether waiting occurrences batch or the latest replaces them. Its settings (schedule, staleness, rate, batching) are `occurrence.Trigger`. ^trigger
- **Action**: what a hook runs, as a definition with no running state (the unexported `action` in `engine/hook.go`): an LLM routine's prompt (`llmRoutine`) or a program; its kind is `engine.Kind`, `llm` or `program`. ^action
- **Run**: carrying out an [[#^occurrence|occurrence]] with a hook's action (`App.Run`): a sample event goes through the hook's trigger first (`App.RunEvent`, as `hooks fire` does), and running now is `App.Run` with a `manual` occurrence. Runs know what's in progress, stop it (`App.RequestStop`) and record it in run status and history (`history.Entry`) with an outcome: `success`, `failed`, `skipped`, `missed`, `needs-reauth` or `stopped` (`runstatus.Outcome`). ^run

## Where it comes from
- **Stream**: a program that prints events, kept in `streams/` and described by `stream.yaml` (`streams.Stream`, package `internal/streams`); `streams.Runner` supervises the installed ones. "Watcher" is its former name. ^stream
  - **poll**: a stream asked every interval for what's new since its cursor
  - **live**: a long-running process that pushes events as they happen
- **External app**: software outside autono that installations depend on: a desktop app, a daemon, a service (`apps.ExternalApp`), an [[#^installation|installation]]. It's kept in `apps/` and described by `app.yaml`: its process (whether it's running is `apps.Running`) and the start and stop scripts that open and quit it, which run only once it's trusted (`trust.ExternalApp`). The CLI and the folder call it an app. ^external-app
- **App dependency**: an installation's need for an [[#^external-app|external app]], running or held closed: a plugin's `pluginapi.AppDependency` (an app, and optionally the tools that need it) in its `Needs` or `Holds`, or `needs` or `holds` in a program's or hook's file (a stream's only `needs`); in the engine an `appDependency`, with its `Source` and whether it's a [[#^hold|hold]]. What needs an app has it opened before it runs, and kept open while it's on. ^app-dependency
- **Hold**: a run's claim on an [[#^external-app|external app]] closed: `holds` in a program's or a program hook's file, or a plugin's `Holds`. The first hold quits the app; the last one to end opens it again if it was running before; meanwhile runs that need it wait, and nothing opens it. A hold whose run died is released (`recoverHolds`). ^hold
- **Clock**: the built-in stream (`engine/internal/clock`): `Clock.Tick` turns hooks' schedules into actual occurrences and hands them to the dispatcher, keeping what it handled in `scheduler-state.json`. ^clock
- **Event**: something a stream emitted (`occurrence.Event`): **observed** (`occurrence.Observed`, printed by an installed stream, with an ID, type, time and data) or **synthetic** (`occurrence.Synthetic`, a time the clock computed, so it can be computed again). ^event
- **Occurrence**: a hook's batch of events, identified by its latest one (`internal/occurrence`): **actual** (`occurrence.Actual`, handed to the dispatcher, then run or recorded) or **expected** (`occurrence.Expected`, enumerated for next runs, gaps, backfill and catch-up). ^occurrence
- **Origin**: how an occurrence came (`Actual.Origin`): `event` (the hook's own stream, the clock included), `manual` (run now, or a sample event from `hooks fire`), `catch-up` or `backfill`. An event from the clock is stored as `schedule` (`Actual.Stored`: occurrence IDs, history, run status, `PA_TRIGGER` and the `trigger` input), under the key `trigger` for historical reasons. ^origin

## When it runs
- **Pipeline**: the daemon's path from the clock and the streams to the dispatcher (`engine/pipeline.go`, type `pipeline`): it offers each event to the hooks listening on its stream, admits it (staleness, rate, the loop pause) and records what's missed. ^pipeline
- **Dispatcher**: the daemon's one run queue (`dispatch.Dispatcher`), fed by the clock and the streams: a hook never overlaps itself, what waits for it is batched or queued (up to 50, `dispatch.MaxPending`), and queued runs go one at a time on the device, whichever goes stale soonest first. ^dispatcher
- **Staleness**: how late an occurrence may still run (`occurrence.Trigger.Staleness`): for a routine, after its scheduled time; for a hook, after its event's time. ^staleness
- **Missed**: the outcome of an occurrence taken on and not run (`runstatus.OutcomeMissed`), recorded once: it went stale, was over the rate, had too many waiting, or the daemon stopped before its turn. ^missed
- **Gap**: an occurrence of a hook whose runs stand alone (`each-run: stands-alone`), within its `catch-up-window`, with no successful run and not dismissed (`runstatus.Gap`). ^gap
- **Catch-up**: running a hook's gaps, oldest first, each as of its own occurrence (`App.CatchUp`, origin `catch-up`). ^catch-up
- **Backfill**: occurrences added for times a routine never had, before it existed or off its schedule (`engine.Backfill`, origin `backfill`); they're gaps until each succeeds or is dismissed. ^backfill

## Whether it may run
- **Trust**: my approval of an installation, recorded in `trust.json` (`trust.Approval`): what it can reach (servers, tools, folder), its program, its trigger, its stream, its permissions and the apps it holds closed; an external app's process and scripts. An installation changed since is untrusted until I trust it again. ^trust
- **Permission**: what an installation needs from the OS (input monitoring, notifications, …; `permissions.All`), declared by plugins, programs, hooks and streams, and checked and requested through the scheduler. ^permission
- **Readiness**: what's known about whether a hook can run (`engine.Readiness`, from `App.Assess`): its run config, problems, trust and warnings; `Readiness.Check` adds the action's live checks (an LLM routine's tools and model). ^readiness
- **Problem**: one reason a hook can't run, with the command that fixes it when there is one (the engine's `problem.Problem`), and whether it's about trust, a permission, an app it needs (not installed, not trusted) or its stream (failing, paused, or needing an app that isn't running). ^problem

## How it's built
- **Installation**: anything I've installed and control: a routine, program, hook, stream or [[#^external-app|external app]] (`engine.Installation`). Each kind is kept by an `engine.Store` (its folder, group, settings prefix and messages), through which deleting, enabling, trusting, settings and name clashes go. ^installation
- **LLM backend**: what runs an LLM routine's prompt, chosen by the `llm.backend` setting: `claude-code`, `codex`, `api` or `none` (`llm.Backend`, one package each under `internal/llm`, picked by `llm/registry`). ^llm-backend
- **MCP client**: connecting to an MCP server, listing and calling its tools, and OAuth sign-ins (`internal/mcp`, `mcp.Client`), given a resolved server spec and a `TokenStore`. ^mcp-client
- **Plugin**: an MCP server a routine can use: one the app ships (`pluginapi.Plugin`, external or in-process) or one added in the config file's `mcpServers`. Finding, adding, removing and connecting them is `internal/plugins` (`plugins.Set`). ^plugin
- **Concept**: a named part of the engine's or the CLI's package, owning its files (`concepts.txt` in `core/internal/engine` and `core/internal/cli`); `make coupling` reports cycles between concepts on every OS and never fails. ^concept
