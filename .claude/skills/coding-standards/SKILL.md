---
name: coding-standards
description: The standards every change to autonomator is held to - simplicity first (complexity is the length of the explanation), tests, decoupling, names, no comments, and the layer boundaries (the UI depends only on the CLI; the edge alone knows words, views and user files; the CLI holds no engine logic; the core uses no plugins; pluginapi is only the plugin contract; plugins are OS-independent; the MCP server is the core's). Use when planning, writing or reviewing a change and before calling one done, and when changing autonomator-ui/, autonomator-tray/ (and its windows/), core/ (core/internal/cli and core/internal/edge especially), core/pluginapi, core/plugins/, the MCP server, contracts/ or the CLI's output, adding anything UI-visible, or touching OS-specific APIs (macOS, launchd, Keychain, systemd, /Applications, ~/Library).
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

**1. Frontends depend only on the CLI.** autonomator-ui, autonomator-tray and autonomator-windows act only by running `autono` commands, and show what they print as is (`status --watch`, `notifications list --pending --json`). They read no core files, know no paths, compute nothing (health, schedules, times) and hard-code no setting keys; their one judgement is that a missing or expired (`validUntil`) status is red. Need something new? Add a `--json` command or field in Go, then display it.

**2. The core doesn't know who calls it.** The CLI is the API (`contracts/`; when a `--json` shape changes, `make contracts`, which the Swift types are generated from). No caller-specific branches, wording or colours.

**3. The CLI holds no engine logic.** `core/internal/cli` parses arguments, calls the engine, prints (`emit`, `--json`) and prompts; it imports other packages only for vocabulary and contract types. If the daemon, the MCP server or a frontend would need the same answer, it lives in the engine: never two copies of a rule, never a callback into the CLI. Only the daemon gathers, judges and runs: a command asks it over its socket and gets the finished answer, and refuses when the daemon isn't running. Model backends sit behind `llm.Backend` (one package each, chosen by `llm/registry`, never branched on by name); `internal/mcp` knows nothing of plugins, secrets, the engine or the CLI; plugins are `internal/plugins`, sign-ins `engine/internal/signin`. Exceptions on purpose (Technical Decisions): Claude Code's status line and the api backend's settings.

**4. One code path for everything installed.** Automations, streams, apps and plugins are each an `engine.Installation` kept by an `engine.Store`; deleting, enabling, trusting, reviewing, settings, names and sign-ins go through it, never a branch on a kind. A hook (`engine.Hook`) is a trigger and an action, and holds its run record. Every automation is an `engine.Automation`, an installation that owns a hook and builds its trigger and action from its definition; a routine is an automation on the clock. The app's gatherers are plain hooks the app owns, never installations. A stream is an Installation, never an Automation.

**5. Events and occurrences are one model, `internal/occurrence`,** and all schedule arithmetic lives there. `engine/internal/clock` turns schedules into occurrences and knows nothing of the engine; one `dispatch.Dispatcher` runs the clock's and the streams' alike.

**6. No cycles between concepts inside a package.** `concepts.txt` (in `engine` and `cli`) gives every non-test file one concept; `make coupling` reports cycles and never fails. A cycle means a boundary is in the wrong place: don't move a function or add an allow-list entry to silence it. Ask whether a concept should be its own package (one sentence without "and", little from its siblings, a small surface, testable alone), whether two concepts are one, or whether shared vocabulary belongs in a leaf package; fix the design, then `concepts.txt`. `wiring.go` alone orders what runs after a run and what a deletion forgets.

**7. The edge is the core's only contact with the outside.** `core/internal/edge/*` holds the words, the files people write and the names things are saved under, everything shown and every command offered, schedules in words, and the startup wiring. The rest of the core is hook-only: it never imports the edge, and knows no routine, file format or wording that depends on the kind.

**8. One thing, one view, no parallel shapes.** A dependency is the thing itself, a node of the graph, never a wrapper around it. A dependent points at the things it needs in one flat list, each marked with whether it needs that thing on or off (`off`: an app held closed while it runs). No kind enums or type checks: each thing has one `View` and answers its own questions.

**9. Migrations convert once and never brick a setup.** Each is its own `migrate*` file, carrying its own knowledge of the old format. It moves, never overwrites; a bad item is left in place and shown as a problem. Steps are never reordered or removed, and only released layouts are migrated from.

**10. The core doesn't know which OS it runs on.** OS-specific things live in the Makefile and `scripts/`, or behind a per-OS file with a fallback for other OSes; `internal/osboundary`'s test enforces it, and `core/` must cross-compile for Linux and Windows.

**11. The core uses no plugins, and a plugin is independent of the OS.** Plugins live in `core/plugins/`, built only on `pluginapi`; an app lists its own in `autonomator.App.Plugins`, and nothing in the core names one. The app's own features, its notifications among them, never go through a plugin: a plugin hands a notification to the app through `pluginapi.Host.Notify`. What a plugin needs from one OS sits in per-OS files inside it.

**12. The MCP server is the core's, not a plugin.** `mcp serve` is the CLI's commands as tools; a plugin that needs the app talks to it through `pluginapi`'s session.

**13. `pluginapi` is only the contract a plugin is written against.** A `Plugin` is either `External` (a preset MCP server) or `InProcess` (Go code that builds one from the `Host` it's given: its config section, secrets, data folder, run, and sessions to the servers it uses). The config file's schema and the engine's run records aren't pluginapi's. Changing it breaks every app built on it: add only what a plugin needs, and say why in Technical Decisions.

**14. Only `core/autonomator`, `core/pluginapi`, `core/plugins/` and `core/serve` are public.** Other apps import them, so keep them small and change them deliberately; `core/serve` imports only the standard library. A package only one other uses goes in that one's `internal/`. Nothing app-specific is a literal: names come from `autonomator.App`.
