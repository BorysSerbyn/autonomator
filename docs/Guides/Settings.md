Back to [[Home]]. See also [[Guides/The menu bar app#Settings|Settings in the app]].

```sh
autono settings list                      # every setting: value, default, description
autono settings list --scope app          # only the app-wide ones (--scope automations: theirs)
autono settings list --routine digest     # one routine's
autono settings get llm.backend
autono settings set llm.backend claude-code
autono settings reset llm.backend         # back to the default
autono settings set providers.ollama.model qwen3:8b   # one provider's
```

`settings set` checks the value before saving it, and changes apply at once (the daemon re-reads them). In the menu bar app, **Settings** holds the app-wide ones and each routine's screen its own.

## App-wide
| Setting | Default | |
|---|---|---|
| `llm.backend` | | The provider your routines run on, by its name: `claude-code`, `codex`, or a model API you added. See [[Guides/Plugins and sign-ins#Model backend\|Model backend]] |
| `llm.needs-provider` | `true` | Whether having no provider enabled is a problem. Off, for a machine that only runs programs and streams. It isn't shown in **Settings** or in `settings list`, and does nothing while one is enabled |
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

## Per provider
A provider's settings are `providers.<name>.<field>`, kept in its file, `providers/<name>.yaml`. `codex` has none, and `claude-code` only its usage limit.

| Field | Default | |
|---|---|---|
| `url` | | Where it is. Anthropic's speaks its own protocol; any other URL, OpenAI's |
| `model` | | The model routines run on, its name on the API (e.g. `qwen3:8b`); a routine naming `anthropic/<model>` on Anthropic's API, or `openai/<model>` on another, keeps its own. Empty: each routine's own |
| `app` | | The app that serves it on this machine (e.g. `apfel`). It's kept open while a routine or hook that's on uses the provider, and closed is a problem only then |
| `context` | `0` | On an OpenAI-compatible server: how many tokens the model holds, prompt and answer together. Below 16000, a run isn't asked for its outcome: it succeeds if the app's own checks pass. `0`: what autonomator knows of the model, as it does of Apple's; if nothing, it's asked |
| `keep-alive` | `1m` | On an OpenAI-compatible server: how long it keeps the model loaded after the last request from anyone (Ollama; other servers ignore it). `0` unloads after each request; empty leaves the server's own (Ollama: 5 minutes) |
| `usage-limit` | `90%` | On `claude-code`: see [[#Usage limit]] |
| `budget-window`, `budget-window-usd`, `budget-weekly-usd` | `5h`, `2`, `20` | On Anthropic's API: see [[#Usage limit]] |

## Per routine
Each automation has settings `automations.<name>.<field>`: `schedule`, `staleness`, `timeout`, `each-run`, `catch-up-window`, and for a prompt `effort`, `folder`, `session`, `concurrency`, `builtinTools`, and `params.<param>` for each parameter. One on events has `rate` too (`autono guide hooks`). Pausing isn't a setting: `autono automations pause <name>` and `resume`, and the same for a stream. The automation's file gives the defaults; a setting overrides the file without editing it, and is kept with the automation, not in `config.yaml`. `autono guide automations` says what each one means ([[Guides/Writing a routine|Writing a routine]]).

```sh
autono settings set automations.digest.timeout 30m
autono settings set automations.digest.params.repo my-org/other-repo
autono settings set automations.digest.builtinTools Read,Grep    # lists are comma-separated here (codex: e.g. shell,web_search)
```

## Usage limit
Keeps scheduled runs from using too much. Each provider has its own limit, which holds back only what runs on it:

- **`claude-code`**: `usage-limit` is a share of your Claude plan's 5-hour and weekly usage. While either is above it, scheduled runs don't start. A run that hits the plan's own limit stops scheduled runs until the limit resets. The app reads your plan's usage from Claude Code itself, with nothing to set up. If it ever can't, setup asks to read it from your Claude Code status line instead (`autono usage statusline install`): your status line keeps showing what it shows now, and `autono usage statusline uninstall` puts it back as it was
- **Anthropic's API**: a dollar budget. Scheduled runs don't start once API spend in the rolling window (`budget-window`, e.g. `5h`) passes `budget-window-usd`, or spend over 7 days passes `budget-weekly-usd`. `0` means no limit
- **Any other API**, and **`codex`**: none. The app can't read Codex's usage or price other APIs' runs, so neither setting applies; a run that hits Codex's own limit fails and says so

A run that doesn't start is recorded as skipped, with the reason, and the dot turns red. Runs you start by hand still run, with a warning. `autono usage` shows where you stand; so does the **LLM usage** card in the Settings window.

## Start at login
The daemon and the menu bar app (on Linux, the tray, in desktop sessions) start at login. `autono login-items status|enable|disable` (or **Start at login** in Settings) changes that; it doesn't start or stop what's running now.
