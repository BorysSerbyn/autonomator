---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the layer boundaries (the UI depends only on the CLI; the edge alone knows words, views and user files; the CLI holds no engine logic; the daemon alone holds state and judges, the app is its graph, a node, a hook and an installation are three things, nodes judge only what they own, every hook belongs to a node, every hook the app owns belongs to a sensor, a controller, an actuator or a reporter, remotes only through their protocol; the core uses no plugins; pluginapi is only the plugin contract; plugins are OS-independent; the MCP server is the core's). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/pluginapi, core/plugins/, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
---

# Coding standards

## Values

**1. Complexity is the enemy.** Complexity is the length of the explanation: everything a reader must hold to predict what the code does — every type, case, condition, flag and exception. It is not how hard the ideas are. A clever design that captures the problem whole is complicated but not complex, and welcome when it makes that explanation shorter. A pile of simple types, flags and special cases is easy line by line and complex as a whole. The same behaviour can almost always be explained with much less; you just have to be creative. Lines and type counts are symptoms, not the measure.

**2. Tests aren't free.** Fewer is better; weigh each one, and ask for a test only when it's worth the weight it adds to every later change. Tests check behaviour, never structure: what a command prints, what lands on disk, what runs and when, through a package's public surface. A test that blocks a refactor without guarding behaviour gets rewritten or deleted.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Names and structure say what code does; reasons go in `docs/Spec/Technical Decisions.md`. Only compiler and tool directives stay, and text that is data (see that file's no-comments decision); contract descriptions are `desc` struct tags.

## Terms

- **The floor** is the Kolmogorov complexity of the behaviour: the length of the shortest possible explanation of what it does. It belongs to the problem, not to our code, and only changing the requirements lowers it.
- **Complexity** is everything above the floor. It lives in one of two places, each with its own cure; find out which before fixing it:
  - **In the model**, the concepts we think in and how they relate. A wrong model makes every explanation long however clean the code is, and only rethinking the problem fixes it.
  - **In the implementation**, code longer than the model needs: duplication, parallel shapes, leftover wrappers. Routine cleanup fixes it.
- **Complicated** means hard to grasp, which is not complex. A design close to the floor may ask more of the reader per sentence; that's fine.
- **Complected** (Rich Hickey's word): braided together so the parts can't be understood apart. It's what makes complicated code bad, and how complexity gets in.

## Architecture boundaries

**1. Frontends depend only on the CLI.** autonomator-ui, autonomator-tray and autonomator-windows act only by running `autono` commands, and show what they print as is (`status --watch`, `notifications list --pending --json`). They read no core files, know no paths, compute nothing (health, schedules, times, the order of rows) and hard-code no setting keys; their one judgement is that a missing or expired (`validUntil`) status is red. Need something new? Add a `--json` command or field in Go, then display it.

**2. The core doesn't know who calls it.** The CLI is the API (`contracts/`; when a `--json` shape changes, `make contracts`, which the Swift types and the frontends' clients are generated from). No caller-specific branches, wording or colours.

**3. The CLI holds no engine logic, and no state.** `core/internal/cli` parses arguments, asks the engine, prints (`emit`, `--json`) and prompts; it imports other packages only for vocabulary and contract types. If the daemon, the MCP server or a frontend would need the same answer, it lives in the engine: never two copies of a rule, never a callback into the CLI. Model backends sit behind `llm.Backend` (one package each, chosen by `llm/registry`, never branched on by name); `internal/mcp` knows nothing of plugins, secrets, the engine or the CLI; plugins are `internal/plugins`, sign-ins `engine/internal/signin`. Exceptions on purpose (Technical Decisions): Claude Code's status line and the api backend's settings.

**4. The daemon alone holds state and judges.** It keeps one live object per thing, each a node holding its definition, its state and its edges. A command asks it over its socket: a question for what the objects hold, `status` for a judgement, a state change for what happened. A command never builds a graph, reads `state.json` or judges for itself; with the daemon down it says so and does nothing. Storage is touched at two moments only: loading `state.json` as the daemon starts, and saving it after a state change. Everything else is the program talking to itself through memory, never through files.

**5. The app is its graph.** Everything the daemon does is a node, or a hook a node owns, run by the one dispatcher: no goroutine, ticker, watcher or loop of its own beside it. Work that repeats is a hook on the clock; work that waits on the outside is a hook on a stream. So anything that can fail fails on a node and shows in the status tree, and anything that runs shows in its owner's last run. Only what carries the graph sits outside it: loading and saving, the servers (the socket and the MCP endpoint), the dispatcher and the stream runner, and the loop of a daemon that refuses newer data and so has no graph.

**6. A node judges only what it owns.** `Problems()` takes nothing and reads only its node's definition and state, so it can't write, make a slow call or reach outside. A node never works out its own status: the walk combines (`engine/internal/statustree`), and `Below` is the dependency edge, so status, trust, resolving a run and dependents are walks over one graph, each keeping its own rules. A problem has no kind; a field on it is allowed only if every consumer can handle it without knowing which problem it's looking at. Nothing stores or clears a problem or a verdict: the judge works them out each time it's asked.

**7. Only sensors, controllers and state changes write state.** A sensor writes what it found out, onto whichever nodes it describes, and only its own core's; a controller writes what it decided; a state change writes what happened or was asked for. All three are changes the daemon applies one at a time: nothing writes a node directly. State is plain data, swapped whole; whatever is worked out from it belongs in `Problems()`, never in the state.

**8. A node, a hook and an installation are three things.** A **node** is a thing in the graph: its definition, state, edges and own `Problems()`. A **hook** is only what runs: a trigger, an action and its last run (`engine.Hook`); it's never a node, and always belongs to one, which judges its runs. A thing owns no hook, except the automation, whose hook runs the user's action; every other hook belongs to a component (rule 9). An **installation** is only how a thing got here: a file someone put in place (`installation.File`) and what comes with it (trust, settings, secrets, enabling, deleting), all through one `engine.Store`, never a branch on a kind.

The thing itself (`streams.Stream`, `programs.Program`, `prompts.Prompt`) doesn't know whether it's installed; a built-in one is the same type with no file, and nothing can pause, delete, edit, trust or set it. A hook hears any stream, installed or built in, and a new source of events is a stream.

**9. Every hook the app owns belongs to a component: a sensor, a controller, an actuator or a reporter.** A component is a node that owns one hook. Memory is the state on the nodes; everything else is the outside, the app's own files included. Every component may read memory. What sets the four apart is what else it reads and where it writes:

| Component | Reads | Writes | Never |
|---|---|---|---|
| Sensor | the outside, plus memory to know what to check | memory | changes the outside |
| Controller | memory | memory | touches the outside |
| Actuator | memory | the outside, to make it match memory | writes memory |
| Reporter | the status | tells: notices and log lines | writes memory or changes the outside |

- **Memory is written only by the daemon's loop.** A sensor returns readings and a controller returns decisions, and the loop applies them.
- **That a hook ran is the loop's bookkeeping.** The loop records every hook's last run; a component never does.
- **Nothing reports its own deeds.** What looks like a record of a deed is either a decision made before the act, which is a controller's, or the result in the world, which a sensor reads. A request to act (asking for a permission, catching up) is a state change a controller hears, never a hook handed an action.
- **Bad news is a fact on the thing.** Whatever a sensor finds out goes on the node it describes. A component's own run fails only when it couldn't do its job.
- **A sensor never reads something only the app writes.** That fact stays in memory, and an actuator alone keeps the file in line. A sensor and an actuator on the same outside thing are for what something else can change.
- **A trigger follows its kind,** so no loop closes inside the app: a sensor is woken only by the outside (a stream or a timer), a controller only by memory, an actuator only by a controller's decision, a reporter only by the status. Nothing a reporter does changes what `status` shows. A loop through the outside is bounded: a change that changes nothing wakes nothing, and the dispatcher caps each hook's rate.

The compiler holds who writes memory (only sensors and controllers return changes) and who wakes whom (each kind's constructor takes only its own trigger). A `depguard` rule holds who touches the outside: only sensors and actuators. Review holds the rest: that a sensor only reads the outside, that an actuator only changes it, and that nothing but the app writes what has no sensor.

**10. A remote is reached only through its protocol.** As a command reaches its own daemon: what it publishes, followed through its session (the app's stream `follow <remote>`, heard by its node's hook `reach <remote>`); a question, answered by the remote, shown and not kept; a state change, sent for the remote to apply. No copy of a remote's state is kept, and a remote's definitions change only on that machine. The protocol serves only what a frontend or the relay sends.

**11. Events and occurrences are one model, `internal/occurrence`,** and all schedule arithmetic lives there. `engine/internal/clock` turns schedules into occurrences and knows nothing of the engine; one `dispatch.Dispatcher` runs every hook, the clock's and the streams' alike, and every run, by hand included, goes through it.

**12. No cycles between concepts inside a package.** `concepts.txt` (in `engine` and `cli`) gives every non-test file one concept; `make coupling` reports cycles and never fails. A cycle means a boundary is in the wrong place: don't move a function or add an allow-list entry to silence it. Ask whether a concept should be its own package (one sentence without "and", little from its siblings, a small surface, testable alone), whether two concepts are one, or whether shared vocabulary belongs in a leaf package; fix the design, then `concepts.txt`. `wiring.go` alone lists the stores, state changes and questions, orders what runs after a run and what a deletion forgets.

**13. The edge is the core's only contact with the outside.** `core/internal/edge/*` holds the words, the files people write and the names things are saved under, everything shown and every command offered, schedules in words, and the startup wiring. The rest of the core is hook-only: it never imports the edge, and knows no routine, file format or wording that depends on the kind.

**14. One thing, one view, no parallel shapes.** A dependency is the thing itself, never a wrapper; a dependent holds one flat list of them, each with `off`. No kind enums or type checks: each thing has one `View` and answers its own questions.

**15. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and is a problem on the app. Steps are never reordered or removed, and only released layouts are migrated from.

**16. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for other OSes; `internal/osboundary`'s test enforces it, and `core/` must cross-compile for Linux and Windows.

**17. The core uses no plugins, and a plugin is independent of the OS.** Plugins live in `core/plugins/`, built only on `pluginapi`; an app lists its own in `autonomator.App.Plugins`, and nothing in the core names one. The app's own features, its notifications among them, never go through a plugin: a plugin hands a notification to the app through `pluginapi.Host.Notify`. What a plugin needs from one OS sits in per-OS files inside it.

**18. The MCP server is the core's, not a plugin.** `mcp serve` is the CLI's commands as tools; a plugin that needs the app talks to it through `pluginapi`'s session.

**19. `pluginapi` is only the contract a plugin is written against.** A `Plugin` is either `External` (a preset MCP server) or `InProcess` (Go code that builds one from the `Host` it's given: its config section, secrets, data folder, run, and sessions to the servers it uses). The config file's schema and the engine's run records aren't pluginapi's. Changing it breaks every app built on it: add only what a plugin needs, and say why in Technical Decisions.

**20. Only `core/autonomator`, `core/pluginapi`, `core/plugins/` and `core/serve` are public.** Other apps import them, so keep them small and change them deliberately; `core/serve` imports only the standard library. A package only one other uses goes in that one's `internal/`. Nothing app-specific is a literal: names come from `autonomator.App`.
