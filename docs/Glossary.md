Back to [[Home]]. See also: [[Spec/Technical Decisions|Technical Decisions]].

The terms the code and the docs use, each defined as the code has it.

## What runs
- **Routine**: a hook on the built-in [[#^clock|clock]]: its trigger is a schedule, its action an LLM prompt or, for a [[#^program|program]], an executable. ^routine
- **Program**: a routine that runs an executable rather than a model (`programs.Program`); hooks and streams run programs too. ^program
- **Hook**: a prompt or program run on a stream's events. In the engine everything that runs is an `engine.Hook`: a [[#^trigger|trigger]] and an [[#^action|action]], on or paused. ^hook
- **Trigger**: when a hook runs: the [[#^clock|clock]] and a schedule (`onSchedule`), or a [[#^stream|stream]] and an event filter (`onEvents`); it turns events into [[#^occurrence|occurrences]] and decides whether waiting ones batch. ^trigger
- **Action**: what a hook runs: an LLM prompt (`llmRoutine`) or a program. It answers what differs between the two: its settings' and secrets' keys under the store that owns it, its view (`kind`, shown as `program` or nothing), whether it has memories, whether it can run without a model, and what its runs record. ^action
- **Run**: carrying out an [[#^occurrence|occurrence]] with a hook's action (`App.Run`), after checking its [[#^dependency|dependencies]]; recorded with an outcome: `success`, `failed`, `skipped`, `missed`, `needs-reauth` or `stopped`. A stop request stops every run of the hook already waiting. ^run

## Where it comes from
- **Stream**: a program that prints events, in `streams/` with a `stream.yaml`; **poll** ones are asked for what's new, **live** ones push. ^stream
- **External app**: software outside autono that installations depend on running or turned off (a desktop app, a daemon, a service): an `apps/` folder with `app.yaml` and the scripts that say whether it's running, open it and quit it, trusted once. ^external-app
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
- **Dependency**: a thing that must hold before a run (`engine.Dependency`): an OS **permission** (requested through the scheduler), a **sign-in** (made with `auth login`; without it a run ends `needs-reauth`), an [[#^external-app|external app]], a stream or a plugin. Whatever depends on things, every installation and hook, has one list (`engine.Dependencies`): each row a dependency and whether it's needed **off**, which only an app can be (only what resolves itself can be off; the walk refuses anything else once). A stream and a plugin are dependencies that depend on things in turn (`engine.Dependent`), so the lists form a graph: an LLM routine lists its plugins and the apps its tools use, a plugin its permissions, sign-in and other apps, a program its permissions, apps and sign-in, a hook its action's and its stream. The walk records, for each thing, what reached it (the dependent itself, or the plugin or stream it's in) and whether that path is behind a thing whose own check fails; a check reads only the paths that aren't, and each thing names itself in a sentence ("its stream keys"); before a run, each thing the walk reaches either resolves itself (an app opened, or quit) or fails the run with its fix. An app needed off is **held**: the first hold quits it and the last reopens it if it was running. ^dependency
- **Trust**: my approval of an installation (`trust.Approval`): what it can reach, its program and its trigger. Trusting one also trusts the untrusted streams and apps it depends on; a change makes it untrusted again. ^trust
- **View**: how a thing describes itself in output, one struct per thing returned by its own `View` (`HookView`, `StreamView`, `AppView`, `PermissionView`, `SignInView`, `PluginView`, `ProgramView`); what a thing depends on is a `DependenciesView`, to which each dependency adds its own view (its permissions, apps and missing sign-ins), with what declares it as `by`. ^view
- **Readiness**: the one answer to whether a routine or hook may run (`engine.Readiness`, from `App.Assess`): its settings, its problems, whether it's trusted (itself and every app or stream it reaches, on any path), and whether a problem keeps it from running. Its view's `trusted` and `turnOn`, the scheduler's standing for it (whether a hook hears, whether a routine stays on the clock and waits for turning on), setup's turn-on step and the keeper's "what's on" all read it. ^readiness
- **Problem**: one reason a hook can't run, as a value (`problem.Problem`): what's wrong ("is paused"), its fix, the thing it's about (`About`: a dependency, or none for its own) and the path that reached it (`By`), phrased only when shown (`Text`: "its stream keys is paused"). The thing answers what follows from it (a permission, the OS pane that grants it): a sign-in or an app the run can still try, ending `needs-reauth` or `failed`, while anything else keeps it from running; a stream or an app says whether it's untrusted, which trusting what depends on it fixes. ^problem

## How it's built
- **Installation**: anything I've installed and control: a routine, program, hook, stream or [[#^external-app|external app]] (`engine.Installation`), each kept by an `engine.Store`. A store names its kind of installation (its noun, also a template's `kind`), builds its settings' keys (`Store.Key`, the one place a key's prefix is made) and its secrets' keys, owns its description files, and reads a template of its kind. Stores share a **group**: the command tree and settings prefix their names live in (`routines`, `hooks`, `streams`, `apps`), where a name is unique. ^installation
- **Sign-in**: whatever owns secrets, by its name: a backend's key, a plugin (an in-process one's declared secrets, a server's OAuth and keys) or an installation with secrets (`engine.SignIn`); `auth login <name>`. A name names one sign-in: what has secrets can't take a sign-in's name. ^sign-in
- **LLM backend**: what runs a prompt (`llm.backend`): `claude-code`, `codex`, `api` or `none`. ^llm-backend
- **MCP client**: connecting to MCP servers, calling their tools and OAuth sign-ins (`internal/mcp`). ^mcp-client
- **Migration**: a one-time conversion of what an earlier version left (folders, files, records, settings, secrets) to the current names and shapes, run when the app or its settings load (`engine/migrate*.go`, counted in `migrated`); nothing else knows a former name. ^migration
- **Plugin**: an MCP server a routine can use: one the app ships (`pluginapi.Plugin`), one added in `mcpServers` (a `pluginapi.Plugin` with its server and permissions), or an account (the plugin it's an account of, under its own name); all are one list (`plugins.Set.List`). A plugin a plugin uses (`InProcess.Uses`) is one of its dependencies. ^plugin
- **Concept**: a named part of the engine's or the CLI's package, owning its files (`concepts.txt`); `make coupling` reports cycles between them. ^concept
