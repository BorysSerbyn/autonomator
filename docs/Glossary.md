Back to [[Home]]. See also: [[Spec/Technical Decisions|Technical Decisions]].

The terms the code and the docs use, each defined as the code has it.

## What runs
- **Routine**: what I see as a prompt or [[#^program|program]] run on a schedule, or only by hand (`routines …`, Routines in the apps). In the engine it's a [[#^hook|hook]] whose trigger is the [[#^clock|clock]], kept in the routine store: `routines/prompts/<name>.prompt` (`_<name>.prompt` beside them are partials) or `routines/programs/<name>/routine.yaml`. ^routine
- **Program**: a routine or hook that runs an executable rather than a model (`programs.Program`), its keys in `routine.yaml` or `hook.yaml` beside it; streams run programs too. ^program
- **Hook**: what I see as a prompt or program run on a [[#^stream|stream]]'s events (`hooks …`, Hooks in the apps), kept in the hook store: `hooks/prompts/<name>.prompt` or `hooks/programs/<name>/hook.yaml`. In the engine everything that runs is an `engine.Hook` (its view `HookView`): a [[#^trigger|trigger]] and an [[#^action|action]], on or paused, read from either store's files; one finder by name (`App.Runnable`, `App.Runnables`), and only what its trigger allows differs. Names are unique across both stores. ^hook
- **Action**: what a hook runs: an LLM prompt (`promptAction`, a Dotprompt file) or a [[#^program|program]]. It answers what differs between the two: its settings, its secrets, what it's `called`, whether it has memories, whether it needs a model, and what its runs record. ^action
- **Trigger**: what sets a hook off: a schedule on the [[#^clock|clock]] or none, by hand (`onSchedule`), or a [[#^stream|stream]]'s events of one type (`onEvents`). It turns events into [[#^occurrence|occurrences]], decides whether waiting ones batch, says when the hook runs in words (`when`), makes its standing and its turn-on, and refuses what doesn't apply to it (an event given to a schedule, a run on events with none). ^trigger
- **Run**: carrying out an [[#^occurrence|occurrence]] with a hook's action (`App.Run`), after checking its [[#^dependency|dependencies]]; recorded with an outcome: `success`, `failed`, `skipped`, `missed`, `needs-reauth` or `stopped`, which says its own health and words (`Outcome.Health`, `Said`). ^run

## Where it comes from
- **Stream**: a program that prints events, in `streams/<name>/` with a `stream.yaml`; **poll** ones are asked for what's new, **live** ones push. ^stream
- **External app**: software outside autono that installations depend on running or turned off (a desktop app, a daemon, a service): an `apps/` folder with `app.yaml` and the scripts that say whether it's running, open it and quit it, trusted once. ^external-app
- **Clock**: the built-in stream that turns schedules into occurrences (`engine/internal/clock`). ^clock
- **Event**: something a stream emitted: **observed** (printed by a stream) or **synthetic** (a time the clock computed). ^event
- **Occurrence**: a hook's batch of events, named by its latest: **actual** (to run) or **expected** (for next runs, gaps, backfill and catch-up). ^occurrence
- **Origin**: how an occurrence came: `event`, `manual`, `catch-up` or `backfill`; a clock event is stored as `schedule`. Programs read it as `PA_TRIGGER`, prompts as `{{trigger}}`. ^origin

## When it runs
- **Pipeline**: the daemon's path from the clock and streams to the dispatcher: it offers each event to the hooks listening, admits it (staleness, rate, loop pause) and records what's missed. ^pipeline
- **Dispatcher**: the daemon's one run queue: a hook never overlaps itself, waiting occurrences batch or queue (up to 50), and queued runs go one at a time, soonest-stale first. ^dispatcher
- **Staleness**: how late an occurrence may still run, after its scheduled time or its event's. ^staleness
- **Missed**: an occurrence taken on and not run (stale, over the rate, too many waiting, or the daemon stopped), recorded once. ^missed
- **Gap**: an occurrence of a hook whose runs stand alone, within its catch-up window, with no successful run and not dismissed. ^gap
- **Catch-up**: running a hook's gaps, oldest first, each as of its own time. ^catch-up
- **Backfill**: occurrences added for times a routine never had; gaps until each succeeds or is dismissed. ^backfill

## Whether it may run
- **Dependency**: a thing that must hold before a run (`engine.Dependency`): an OS **permission**, a **sign-in** (without it a run ends `needs-reauth`), an [[#^external-app|external app]], a stream or a plugin. Whatever depends on things has one list (`engine.Dependencies`), each row a dependency and whether it's needed **off** (only an app can be: it's **held**, quit for the run and reopened after). A stream and a plugin depend on things in turn (`engine.Dependent`), so the lists form a graph, walked once per check; each dependency answers for itself (its problem, its outcome, whether it's untrusted, its row's view, its setup step), and one that resolves itself (`Resolvable`: an app opened or quit) does so before a run. ^dependency
- **Dependents**: what depends on a thing, on every thing's view (`dependents`: each `{name, off}`), from one index of every installation's walk. ^dependents
- **Trust**: my approval of an installation (`trust.Approval`): what it can reach, its program and its trigger. Trusting one also trusts the untrusted streams and apps it depends on; a change makes it untrusted again. One review over any installation (`App.ReviewTrust`). ^trust
- **Readiness**: the one answer to whether a hook may run (`engine.Readiness`, from `App.Assess`): its settings, its problems (a broken config is its one problem), its own trust kept apart, and whether a problem keeps it from running. Its view's standing, the scheduler's, setup's turn-on step and the keeper's "what's on" all read it. ^readiness
- **Problem**: one reason something can't run. In the engine a value (`problem.Problem`: what's wrong, its fix, the thing it's about and the path that reached it), phrased only when shown ("its stream keys is paused"); in output one shape (`runstatus.Problem`: `text`, `fix`, `untrusted` for its own trust, `stream` for its stream's), which a doctor finding embeds. ^problem

## What it shows
- **View**: how a thing describes itself in output, one per thing (`HookView`, `StreamView`, `AppView`, `PermissionView`, `SignInView`, `PluginView`, `ProgramView`), with its own words (`when`, `stateText`, `summary`…) so frontends say them as they are. A hook's view embeds its run-status entry. A view's `dependencies` is one list of `DependencyRow`: the thing's name, what it's `called`, what declares it (`by`), `off`, `trustedToo`, and the thing's own view in the one field of its kind. ^view
- **Action** (of a view): something that can be done now, with its `label`, the command that does it, and whether it needs a `confirm` or a `review` first (`engine.Action`), listed by a view and by a setup step. A remote's row keeps those its core takes from here. ^view-action
- **Target**: where clicking a notification or a status reason leads (`action`: `show-run`, `open-url`, `show-stream`…, with what it's about), worked out by the core once. ^target

## How it's built
- **Installation**: anything I've installed and control: a routine, hook, stream or [[#^external-app|external app]] (`engine.Installation`), each kept by its `engine.Store` (`Routines` and `Hooks`, both a `hookStore`; `Streams`, `Apps`). A store names its kind (also a template's `kind`: `routine`, `hook`, `stream`, `app`), builds its settings' keys (`Store.Key`: `routines.<name>.<field>`, `hooks.<name>.<field>`, `streams.<name>.<field>`) and secrets' keys (`program/<name>/<secret>`, `hook/<name>/<secret>`, `stream/<name>/<secret>`), owns its files and reads a template of its kind. Names are unique across all of them. ^installation
- **Sign-in**: whatever owns secrets, by its name: a backend's key, a plugin (an in-process one's declared secrets, a server's OAuth and keys) or an installation with secrets (`engine.SignIn`); `auth login <name>`, `auth status` lists them (`SignInView`). ^sign-in
- **LLM backend**: what runs a prompt (`llm.backend`): `claude-code`, `codex`, `api` or `none`; each gives its usage meter (`usage.Meter`: plan, budget or none). ^llm-backend
- **MCP client**: connecting to MCP servers, calling their tools and OAuth sign-ins (`internal/mcp`). ^mcp-client
- **Migration**: a one-time conversion of what an earlier version left (folders, files, records, settings, secrets) to the current names and shapes, run when the app or its settings load (`engine/migrate*.go`, counted in `migrated`); nothing else knows a former name. ^migration
- **Plugin**: an MCP server a hook can use: one the app ships (`pluginapi.Plugin`), one added in `mcpServers`, or an account (the plugin it's an account of, under its own name); all are one list (`plugins.Set.List`). Its dependencies, plugins it uses included (`pluginapi.Server`), are one list. ^plugin
- **Vocabulary**: every word that differs between routines and hooks, and the words frontends show (store names, folders, file names, key prefixes, sections, problem titles, setup groups, action labels and tooltips), in one leaf concept (`engine/vocabulary.go`); the stores (`engine/hookstore.go`) and the CLI's two trees (`cli/group.go`) are built from it. ^vocabulary
- **Concept**: a named part of the engine's or the CLI's package, owning its files (`concepts.txt`); `make coupling` reports cycles between them. ^concept
