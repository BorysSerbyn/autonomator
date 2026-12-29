Back to [[Home]]. See also [[Guides/The menu bar app#Settings|Settings in the app]].

```sh
autono settings list                      # every setting: value, default, description
autono settings list --scope app          # only the app-wide ones (--scope automations: theirs)
autono settings list --routine digest     # one routine's
autono settings get llm.backend
autono settings set llm.backend claude-code
autono settings reset llm.backend         # back to the default
```

`settings set` checks the value before saving it, and changes apply at once (the daemon re-reads them). In the menu bar app, **Settings** holds the app-wide ones and each routine's screen its own.

## App-wide
| Setting | Default | |
|---|---|---|
| `llm.backend` | `api` | What runs your routines: `claude-code`, Claude Code on your Claude subscription (recommended); `api`, a model API with your key, Anthropic's (paid per token) or any OpenAI-compatible one, hosted or your own such as Ollama (experimental, untested); `codex`, OpenAI's Codex CLI (experimental, untested); `none`, no model, for a machine that only runs programs, program hooks and streams. See [[Guides/Plugins and sign-ins#Model backend\|Model backend]] |
| `llm.api.url` | `https://api.anthropic.com` | With `api`: the model API. Anthropic's speaks its own protocol; any other URL, OpenAI's (e.g. Ollama's `http://localhost:11434/v1`). See [[Guides/Plugins and sign-ins#A model API\|A model API]] |
| `llm.api.model` | | With `api`: the model routines run on, its name on the API (e.g. `qwen3:8b`); a routine naming `anthropic/<model>` on Anthropic's API, or `openai/<model>` on another, keeps its own. Empty: each routine's own |
| `llm.api.app` | | With `api`: the app that serves `llm.api.url`, when that's on this machine (e.g. `apfel`). It's kept open, and the backend is red while it's closed |
| `llm.api.context` | `0` | With `api` on an OpenAI-compatible server: how many tokens the model holds, prompt and answer together. Below 16000, a run isn't asked for its outcome: it succeeds if the app's own checks pass. `0`: what autonomator knows of the model, as it does of Apple's; if nothing, it's asked |
| `llm.api.keep-alive` | `1m` | With `api` on an OpenAI-compatible server: how long it keeps the model loaded after the last request from anyone (Ollama; other servers ignore it). `0` unloads after each request; empty leaves the server's own (Ollama: 5 minutes) |
| `llm.usage-limit` | `90%` | With `claude-code`: see [[#Usage limit]] |
| `llm.budget.window`, `llm.budget.window-usd`, `llm.budget.weekly-usd` | `5h`, `2`, `20` | With `api` on Anthropic's API: see [[#Usage limit]] |
| `history.retention-days` | `90` | How long run history and logs are kept |
| `notifications.retention-days` | `30` | How long the app's notifications are kept; ones waiting for you to acknowledge them are kept until you do |
| `runs.failure-notifications` | `true` | The app's own notification when a routine, hook, stream or app turns red, and when it recovers |
| `mcp.connect` | `true` | Connect Claude Code (or Codex), when it's the backend, to the app's MCP server, so its sessions can use the app. Off, its config is left as it is. |
| `apps.keep-open` | `true` | Keep open the apps that routines, hooks and streams need (iMCP, say): the daemon runs an app's start script while one that's on needs it and it isn't running. Off, a closed one stays closed until a run opens what it needs first. `plugins.open-apps` was its name |
| `remotes.other-apps` | `true` | Whether a remote can be another app built on the same engine, when it speaks the same protocol; off, only this app. See [[Guides/Remotes\|Remotes]] |
| `app.dev-mode` | `false` | Show how the app works inside: the graph page also offers its **Control loops** and its **Evaluators** |
| `memories.max-chars` | `4000` | How much each memories file may hold |
| `update.auto` | `true` | Install new releases by themselves, as soon as no routine or hook is running (also the switch in **Updates**); see [[Guides/Getting started#Update\|Update]] |
| `update.source-dir` | | The checkout `update` builds from when no release has a download for this machine (empty: the one this build came from) |

## Per routine
Each automation has settings `automations.<name>.<field>`: `schedule`, `staleness`, `timeout`, `each-run`, `catch-up-window`, and for a prompt `effort`, `folder`, `session`, `concurrency`, `builtinTools`, and `params.<param>` for each parameter. One on events has `rate` too (`autono guide hooks`). Pausing isn't a setting: `autono automations pause <name>` and `resume`, and the same for a stream. The automation's file gives the defaults; a setting overrides the file without editing it, and is kept with the automation, not in `config.yaml`. `autono guide automations` says what each one means ([[Guides/Writing a routine|Writing a routine]]).

```sh
autono settings set automations.digest.timeout 30m
autono settings set automations.digest.params.repo my-org/other-repo
autono settings set automations.digest.builtinTools Read,Grep    # lists are comma-separated here (codex: e.g. shell,web_search)
```

## Usage limit
Keeps scheduled runs from using too much, depending on the backend:

- **`claude-code`**: `llm.usage-limit` is a share of your Claude plan's 5-hour and weekly usage. While either is above it, scheduled runs don't start. A run that hits the plan's own limit stops scheduled runs until the limit resets. The app reads your plan's usage from Claude Code itself, with nothing to set up. If it ever can't, setup asks to read it from your Claude Code status line instead (`autono usage statusline install`): your status line keeps showing what it shows now, and `autono usage statusline uninstall` puts it back as it was
- **`api` on Anthropic's API**: a dollar budget. Scheduled runs don't start once API spend in the rolling window (`llm.budget.window`, e.g. `5h`) passes `llm.budget.window-usd`, or spend over 7 days passes `llm.budget.weekly-usd`. `0` means no limit
- **`api` on any other API**, and **`codex`**: none. The app can't read Codex's usage or price other APIs' runs, so neither setting applies; a run that hits Codex's own limit fails and says so

A run that doesn't start is recorded as skipped, with the reason, and the dot turns red. Runs you start by hand still run, with a warning. `autono usage` shows where you stand; so does the **LLM usage** card in the Settings window.

## Start at login
The daemon and the menu bar app (on Linux, the tray, in desktop sessions) start at login. `autono login-items status|enable|disable` (or **Start at login** in Settings) changes that; it doesn't start or stop what's running now.
