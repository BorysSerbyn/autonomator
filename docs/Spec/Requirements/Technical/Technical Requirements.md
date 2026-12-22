Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Spec/Requirements/Technical/Distribution|Technical: Distribution]], [[Spec/Technical Decisions|Technical Decisions]], [[Glossary]].

What something outside the code relies on: files, formats, protocols, limits, and what keeps it secure. Fields and flags are in `contracts/` and `autono guide`, which are made from the code; how the code is built is in the `coding-standards` skill.

## The core, and apps built on it
- **One Go binary**, `autono`: the engine, the daemon and the CLI
- **An app built on it** is a Go module that requires this one, with its own main package and templates. It says its name, command, folder, bundle prefix, where its releases are, who signs them and where its bugs go (`autonomator.App`), and hands that to `autonomator.Main`
- **What other modules may import** is `core/autonomator` and `core/serve`, the client of [[#`autono serve`|the serve protocol]], which needs only the standard library
- **What only one OS has** is a requirement of that OS alone: the engine behaves the same on each

## The data folder
Everything the app keeps is in the per-user config folder (`~/Library/Application Support/autonomator` on macOS, `~/.config/autonomator` on Linux, `%APPDATA%\autonomator` on Windows). `--config` points at another config file, whose folder is then the data folder.

| Path | What | Mine to edit |
|---|---|---|
| `config.yaml` | Plugins, accounts, remotes and settings | yes |
| `automations/prompts/<name>.prompt` | A prompt; `_<name>.prompt` beside them are partials | yes |
| `automations/programs/<name>/` | A program: `automation.yaml` and the app's copy of its executable | yes |
| `streams/<name>/`, `apps/<name>/` | A stream's `stream.yaml` or an app's `app.yaml`, and the app's copies of what they run | yes |
| `memories/` | `_global.md`, and one file per automation, a memory per `- ` line | yes |
| `plugins/<name>/` | Plugins added from a folder | |
| `program-data/<name>/`, `hook-data/<name>/`, `stream-data/<name>/` | Where a program or a stream works | |
| `history/<name>/`, `gaps/<name>/`, `notifications/` | Runs, gaps and notifications, a JSON file each | |
| `state.json` | The daemon's saved copy of what must outlive a restart | |
| `secrets.json` | A server's secrets; a desktop keeps them in the OS's store | |
| `mcp.json` | Where the daemon serves MCP, and its token | |
| `mcp-changes.jsonl`, `update.log` | What Claude changed, and updates | |

- **A file I edit is noticed within seconds**, with no restart
- **Config is read strictly**: a key it doesn't know is an error. A config that doesn't load stops nothing: the daemon runs, the error shows once, on the config, and each setting that can't be read takes its default
- **Comments in `config.yaml` are kept** when the app changes a setting
- **Files are written whole**, so a crash never leaves half of one
- **A saved file the daemon can't read is set aside**, never overwritten, and shown as an error until I repair or delete it
- **What an earlier version left is converted once**. What can't be is left as it was, shown with what to do, and tried again until it works; a conversion never replaces what's already there
- **Data a newer version converted** is left alone by an older one, which runs nothing

## The CLI and its contract
- **Every command a frontend needs has `--json`**, with a stable shape. A command that fails prints `{"error": "..."}`
- **`contracts/` is generated from the code** and committed: every command and flag, a schema for each `--json` output, every setting, run status, notifications, and the serve protocol. A test fails when it's out of date, and frontends generate their types from it
- **Frontends read none of the core's files** and connect to no remote. They get everything from the CLI, words included, and add only how it's shown
- **`status --watch` and `automations list --watch`** print a JSON line each time what they show changes, the list at most once a second. A list that can't be had prints as empty, and the status says why. A status says until when it's valid (`validUntil`), so a daemon that hangs shows as red
- **The daemon makes the changes** to automations, streams, apps, plugins, remotes, templates and settings: with it down, a command that changes one says so and changes nothing
- **Commands find what a terminal finds**: the daemon and what a frontend starts use my login shell's `PATH`
- **Commands' former names still work** (`routines`, `hooks`, `watchers`, `doctor`), so what I scripted goes on working
- **`autono guide`** holds every field of the files I write, generated from the code, with examples that tests run

## Settings
- **Under `settings:` in `config.yaml`**, changed with `settings set` or by hand. Every one, with its type, default and limits, is in `contracts/settings.schema.json` and `settings list`
- **An automation's own** are `routines.<name>.<field>`, or `hooks.<name>.<field>` for one on events, and win over its file. A stream has `streams.<name>.enabled`
- **What's created is off** before its file is written, so it never runs by accident

## Automations' files
- **A prompt** is a Dotprompt file, with the app's own fields as `autonomator.<field>`. An unknown field, invalid YAML or an empty file is refused
- **A program** is a folder with `automation.yaml`, read strictly
- **What sets it off** is `schedule` (cron, local time) or `on` (a stream, and one of its event types); with neither it runs only by hand
- **Names** are lowercase letters, digits and dashes
- **Tools**: each tool a prompt lists must be offered by exactly one of its servers, or be named `server/tool`. The model sees the second kind as `server__tool`, the same on every backend
- **Inputs of every prompt**: `today`, `now`, `since` (the start of the previous workday) and `trigger`, worked out from the time the run is for, and its parameters; on events, `event` and `events` too
- **The outcome contract**: a prompt says what done means and the only cases of nothing to do, and can name writes that must have succeeded. One without it can't be added; one already there runs, with a warning

## Running a program
- **Its environment is only this**: a `PATH` fixed for the OS, `HOME`, `TMPDIR`, the desktop session's display, its secrets under the names it chose, and:

| Variable | What |
|---|---|
| `PA_TRIGGER`, `PA_FOR`, `PA_RUN_ID` | What set it off (`schedule`, `manual`, `backfill`, `catch-up`, `event`), the time it's for, and the run's ID |
| `PA_RESULT` | A file whose first line is the run's reason |
| `PA_NOTIFY` | A file with a notification per line, as JSON: `title`, `body`, `url`, `urgent`, `acknowledge` |
| `PA_APP`, `PA_CONFIG` | The app's executable and config file, so it can run the CLI |
| `PA_CURSOR`, `PA_STREAM` | For a stream: its saved cursor and its name |

- **Windows adds** the variables its own programs need, and its `PATH` is the system's and mine
- **On an event** its stdin is the event, as one JSON object
- **A dry run** adds `--dry-run` for a program that writes
- **Exit 0 is success**. On another code the reason is `PA_RESULT`'s line, or the last line it printed
- **Checked right before it starts**: one whose copy isn't what I trusted doesn't run
- **Stopping** asks it to end, and kills it after its `stop-grace` (5 seconds unless given, 10 minutes at most). Everything it started ends with it, and nothing it runs outlives the daemon, even if the daemon crashes
- **Output kept**: the first and last 32 KiB

## Streams and events
- **`stream.yaml`** is read strictly. Its `mode` is `poll` (every minute unless it says, at least 5 seconds apart) or `live`
- **It prints JSON lines**: an event, `{"id", "type", "at", "data"}`, of which `id` and `type` are required, or `{"cursor": "..."}`, handed back at its next start. A line is at most 1 MiB, and one poll's output 16 MiB
- **An event is handed on at most once**: an ID isn't taken again for 7 days, among the stream's last 5,000
- **A failed poll** drops its events and cursor, so the next one reads them again. A live stream that ends is started again, waiting longer each time, up to 5 minutes
- **Events that wait**: up to 50 behind a run, or the latest 100 for a prompt that takes them in batches
- **An event is outside data**: a prompt gets it inside a block that says so, escaped so it can't close the block
- **Pings** are served on `127.0.0.1` alone, at `/ping/<id>`, by `GET`, `POST` or `HEAD`; the ID is a secret, kept with the others and never logged. The port is `pings.port`, or one worked out from the config file's path

## Apps the automations need
- **`app.yaml`** names three scripts: `running` exits 0 when the app is running and 1 when it isn't, and anything else, or 10 seconds without an answer, is an error; `start` and `stop` open and quit it
- **Never opened or quit twice at once**, and never quit while something uses it

## Permissions
- **The ones that can be declared**: `input-monitoring`, `accessibility`, `screen-recording`, `notifications`, `full-disk-access`, `calendars`, `contacts`, `reminders`, `microphone`, `camera`, `automation`. Any other is refused
- **macOS grants them to the app**, not to the program that asks, so the core is signed as the app. Full disk access and automation can't be read there, and are shown as not checked

## Plugins
- **In `config.yaml`**: `mcpServers.<name>`, a local `command` or a remote `url`, with what it needs to sign in; and `accounts.<name>.of`, another account of one
- **Secrets are only named there**, as `{secret-key}`; the values are in the secrets store
- **A tool that doesn't declare `readOnlyHint` is a write**. A plugin added from a folder must annotate every tool; for another server it's a warning
- **Tried before it's added**: it must offer tools with valid schemas. There, and in a run, one that doesn't answer within 90 seconds has failed
- **A plugin folder** has a `plugin.yaml`, and neither its command nor a link in it may point outside it

## Templates
- **A template is a prompt file, or a folder with `template.yaml`** and one description file, which decides what it installs. The folders above it are its tags, and `projects/<project>/` makes it that project's
- **A template with a build** is built from its source as it's installed
- **Whether one changed** is judged by its content, not its version, which is only shown
- **An app's own templates are checked** by `autonomator.CheckTemplates`: each loads, renders, and has what it needs

## Model backends
- **`claude-code` and `codex` run the CLI I have installed**, without its own setup: none of my MCP servers, hooks, memory or project settings, and no API key from the environment. Only the prompt's tools and the built-in tools it lists are offered
- **CLI versions**: one too old to work with is a problem that says how to update it; what the app knows of a CLI is kept per version, so a newer one goes on working as the last it knows
- **`api` keys** are stored per protocol, so a key is only ever sent to its own kind of API. An OpenAI-compatible server needs none unless it asks
- **Effort, folder instructions and structured results** work on each backend as far as it supports them; what one doesn't support is a problem before the run, or said in its settings
- **A tool call may take an hour**; the run's timeout is what ends it. Ending a run ends its CLI, what the CLI started, and its calls

## Usage limit
- **`claude-code`**: `llm.usage-limit`, a share of the plan's 5-hour and weekly usage, read from Claude Code without spending tokens, at most every 10 minutes. If it can't be read, runs go ahead, and setup offers to read it from Claude Code's status line, keeping the one I had
- **`api` on Anthropic's API**: dollars per window and per week, from each run's tokens and a price table. A run on a model with no known price isn't counted, and says so
- **Any other API, and `codex`**: none, and nothing is priced
- **Only runs on a schedule or an event** are held to it

## Runs
- **What decides the outcome**, strongest first:
  1. the backend failed, or the run timed out: `failed`
  2. a sign-in failed: `needs-reauth`
  3. a write's last attempt failed: `failed`, whatever the model says
  4. the model's own report, held to the outcome contract. No report is a failure
- **Dry runs** hold back every tool not marked read-only and record what it would have sent. An agent CLI gets only its read-only tools. They leave no history
- **Records** keep the inputs, each tool call with its arguments and result (4 KiB a call, 64 KiB a run), tokens, the final text, or a program's output. What looks like a secret is removed before anything is saved
- **History** is kept 90 days and 10,000 runs an automation, unless I change it
- **Timeout**: 20 minutes unless it says, from when the run starts, not while it waits. One still going 5 minutes past it is shown as stuck
- **After sleep**, nothing starts for 15 seconds, for the network
- **Marked handled before it runs**, so a crash never runs the same occurrence twice. A run the daemon was stopped in is failed as interrupted

## Notifications
- **`notify_me(title, body?, url?, urgent?, acknowledge?)`** is the tool, given to a prompt that lists it; programs use `PA_NOTIFY`. At most 20 a run, either way
- **Frontends deliver them**: they list those pending, show them, and mark them delivered. Where notifications aren't allowed yet, they stay pending, and one already acknowledged is never shown
- **An ID is for good**: a notification keeps the ID it was made with, through every update

## The daemon
- **Started at login and kept running by the OS**, one per data folder. It does its own scheduling
- **Commands reach it over a socket only I can open**, in the data folder
- **It judges the status at every change**, and at least every 30 seconds
- **Its log** has a line for each change of a node's status. On macOS and Windows it's kept to 10 MiB and one older file; on Linux it's in the journal

## Sign-ins and secrets
- **Kept in the OS's store**: the Keychain, the Secret Service or the Credential Manager. A server's are in `secrets.json`, which only I can read (`0600`)
- **Never in config, in a command's arguments, in logs or in the chat**. They're typed in the terminal, or on a page on my own machine
- **OAuth** is done in the browser with PKCE, and refresh tokens are renewed and saved. Two processes never refresh the same one at once
- **A secret that can't be read is never taken for one that isn't there**: a locked keyring is said to be locked
- **A run never opens a browser**

## The app's MCP server
- **Served by the daemon on `127.0.0.1`**, over Streamable HTTP, at `/mcp`, and `/mcp/read-only` with only the tools that read. Every request needs the token in `mcp.json`, made new each time the daemon starts, and DNS rebinding is refused
- **`autono mcp serve`** relays a client that speaks stdio, and stays connected through the daemon's restarts and updates
- **`autono mcp connect`** registers it with Claude Code and Codex. The daemon does it by itself for the one that's the backend, unless `mcp.connect` is off
- **The tools are CLI commands**, the ones making an automation takes, named by their path (`automations_create`). A test holds the list and its instructions to a budget
- **What the user should decide isn't offered**: trusting, adding a stream or an app, `--extra`, uninstalling, running the daemon
- **Every call that changes something is logged** in `mcp-changes.jsonl`, without secrets

## `autono serve`
- **What another core or the relay runs over SSH**: newline-delimited JSON on stdin and stdout. It opens no port
- **It says hello first**, with its protocol version, app, OS, and whether its key is held to reading. Another protocol version is refused as incompatible, saying which side to update
- **Requests are named commands with checked arguments**, never a command line. What each takes and answers is in `contracts/serve.yaml`
- **What it allows**: looking, running, stopping, pausing, resuming, catching up, backfilling, dismissing, exporting logs, and acknowledging notifications. Never adding, editing, deleting, trusting, signing in or changing settings, nor anything about its own remotes
- **`--read-only`** allows only looking, and leaves out tool calls, inputs, output, files and what a run said
- **It sends without being asked**: its status, its lists and its notifications, whenever they change
- **A run it started goes on** when the connection drops

## Remotes
- **In `config.yaml`**: `remotes.<name>`, with the `destination` given to `ssh` and the `command` to run there
- **Through my own `ssh`**, with my config and keys, never asking for a password and never accepting an unknown or changed host key
- **Nothing of a remote is saved here**: what it published is in the daemon's memory until it's removed or the daemon stops
- **Watching is always read-only**; only an action asks for more
- **The `authorized_keys` line** `remotes add` prints limits a key to `serve`, and `serve --read-only` to looking

## The relay
- **A separate Go module and binary**, `autono-relay`, for Linux on amd64 and arm64, sharing only `core/serve` with the core. It works with any core on the same protocol
- **`relay.yaml`** holds where it listens (`127.0.0.1:8470` unless I change it), the proxies it trusts, whether it pushes and updates itself, the heartbeat address, and its remotes. The folders are given by `--config` and `--state`, and it needs to write only the second
- **It refuses a core that doesn't force its key to read-only**, and prints the `authorized_keys` line that does
- **Its own SSH key and known hosts**, never mine
- **Pages are drawn on the server** and never cached. It serves plain HTTP and leaves HTTPS to what's in front of it
- **Times** are in its own time zone (`TZ`); a core's own words keep the core's

### Signing in to it
- **Passwords** are at least 12 characters and kept as Argon2id hashes. Changing one ends every session
- **A session** is a random token kept hashed, in a cookie scripts and other sites can't use, good for 30 days after its last use
- **Nothing is shown without one** but the sign-in page and static files. A form posted from another site is refused
- **Failed sign-ins** from one address are slowed after 5, up to 5 minutes apart, and logged

### Pushing
- **Web Push**, encrypted for the browser, and **ntfy**; at most 20 targets
- **It never sends to its own machine or a link-local address**, checked after DNS and as it connects, and follows no redirect. Private networks are allowed
- **Sent once**: a notification leaves the outbox when each target has been tried, and a restart sends what was left
- **Targets' credentials** are never shown or logged

### Updating itself
- **Only to the latest release**, over https, checked against its `SHA256SUMS` when it's downloaded and again, against a fresh copy, before it runs. Never to an older one or a pre-release
- **One that dies within a minute** isn't tried again

## The macOS app
- **Swift**, for macOS 14 or later on Apple silicon, over the CLI alone
- **Delivers notifications only once macOS allows them**, so none is lost before I answer

## The tray and the window, on Linux and Windows
- **Two programs in Go**, over the CLI alone: the tray, and the window it opens
- **Linux**: the desktop's own tray and notification services over D-Bus, on X11 and Wayland. GNOME shows a tray only with its AppIndicator extension; the app menu's entry opens the window without one
- **A window that can't open** is a notification saying why, and that the CLI still works
- **One that waits** for a command never holds up the menu

## Linux
- **A server runs without a session** once lingering is on, which is mine to turn on
- **A program gets the display** only if the desktop session gives it to systemd, as GNOME and KDE do

## Windows
- **Windows 10 (1809) or later, amd64**, in my own user, with no admin rights. Windows on Arm runs it emulated
- **An executable** is a file with one of `PATHEXT`'s extensions, or a `.ps1`
- **No secrets over SSH**: a session signed in with a key can't reach the Credential Manager, so sign-ins are done on the desktop
