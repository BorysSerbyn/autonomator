Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Spec/Requirements/Technical/Distribution|Technical: Distribution]], [[Spec/Technical Decisions|Technical Decisions]], [[Glossary]].

What something outside the code relies on: files, formats, protocols, their limits, and what keeps them secure. What the app does with them is in the [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]]. Fields and flags are in `contracts/` and `autono guide`, which are made from the code; how the code is built is in the `coding-standards` skill.

## The core, and apps built on it
- **One Go binary**, `autono`: the engine, the daemon and the CLI
- **An app built on it** is a Go module that requires this one, with its own main package and templates. It says its name, command, folder, bundle prefix, where its releases are, who signs them, where its bugs go, which pages it adds and which one it opens on (`autonomator.App`), and hands that to `autonomator.Main`
- **What other modules may import** is `core/autonomator`; `core/serve`, the client of [[#`autono serve`|the serve protocol]], which needs only the standard library; and, to draw pages of its own, `autonomator-tray/windows/appwindow` and the Swift library `AutonomatorApp`. A page is given a way to run the CLI and to follow what a command prints, which stops when the page is left

## The data folder
Everything the app keeps is in the per-user config folder (`~/Library/Application Support/autonomator` on macOS, `~/.config/autonomator` on Linux, `%APPDATA%\autonomator` on Windows). `--config` points at another config file, whose folder is then the data folder.

| Path | What | Mine to edit |
|---|---|---|
| `config.yaml` | The app's settings | yes |
| `automations/prompts/<name>.prompt` | A prompt; `_<name>.prompt` beside them are partials | yes |
| `automations/programs/<name>/` | A program: `automation.yaml` and the app's copy of its executable | yes |
| `streams/<name>/`, `apps/<name>/` | A stream's `stream.yaml` or an app's `app.yaml`, and the app's copies of what they run | yes |
| `plugins/<name>/` | A plugin: its `plugin.yaml`, and its code when that's in the folder | yes |
| `datasets/<name>/` | A dataset's `dataset.yaml` | yes |
| `remotes/<name>.yaml` | A remote | yes |
| `providers/<name>.yaml` | A provider | yes |
| `program-data/<name>/`, `stream-data/<name>/` | Where a program or a stream works | |
| `dataset-data/<name>/` | What's in a dataset, changed only through its commands: a folder per version (`v2/`), with its files beside the `dataset.yaml` they fit. The highest is what it holds. What didn't fit is in `set-aside/` | |
| `history/<name>/`, `notifications/` | Runs, the gaps among them, and notifications, a JSON file each | |
| `session-folders/<name>/`, `reports/` | Where a prompt that saves its session works, and runs written out to read | |
| `state/`, `seen/`, `spent/` | What the daemon must know after a restart: what it keeps of each thing I installed (its trust, pause, settings and memories, the template it came from, up to when it has heard the clock, the times I backfilled, and which gaps I dismissed or asked to catch up on), a file each, each stream's log (the events it gave, with what they hold until each has run or is recorded as missed, where it's read to and what it's failing of), and the week's spend | |
| `to-do-converted/` | What an upgrade replaced of the lists earlier versions kept of what's to run, as it was | |
| `built-for-review/` | What a page's last review built. It goes once the page is installed or uninstalled, I say no in the terminal, or the daemon starts; Cancel in Settings leaves it | |
| `daemon.sock` | Where commands reach the daemon | |
| `secrets.json` | A server's secrets; a desktop keeps them in the OS's store | |
| `mcp.json` | Where the daemon serves MCP, and its token | |
| `mcp-changes.jsonl`, `update.log` | What Claude changed, and updates | |

- **Anything else in it** is the daemon's own bookkeeping, and may change between versions
- **Config is read strictly**: a key it doesn't know is an error. While it doesn't load, the daemon goes on, but no automation runs: each takes its settings from it. The error shows once, on the config. A setting in the wrong place is yellow, and stops nothing
- **Comments in `config.yaml` are kept** when the app changes a setting
- **Files are written whole**, so a crash never leaves half of one
- **A saved file the daemon can't read is set aside**, never overwritten, and shown as an error until I repair or delete it
- **A conversion** of what an earlier version left never replaces what's already there

## The CLI and its contract
- **Every command a frontend needs has `--json`**, with a stable shape. A command that fails prints `{"error": "..."}`
- **`contracts/` is generated from the code** and committed: every command and flag, a schema for each `--json` output, every setting, run status, notifications, and the serve protocol. A test fails when it's out of date, and frontends generate their types from it
- **`--watch`** prints a JSON line each time what a command shows changes, a list at most once a second. What a frontend keeps on screen has it: the status, the lists of automations, streams, notifications and remotes, setup, usage, and how an update is going. What can't be had prints an `error`, except the list of automations, which prints as empty while the status says why. A status says until when it's valid (`validUntil`), so a daemon that hangs shows as red
- **The daemon answers for what's installed**: a command that shows or changes automations, streams, apps, plugins, remotes, templates or settings, or shows runs, asks it, and reads none of my files itself. With it down, such a command says so and changes nothing. `paths`, `guide`, `version` and `update` need no daemon
- **Commands find what a terminal finds**: the daemon and what a frontend starts use my login shell's `PATH`
- **Commands' former names still work** (`routines`, `hooks`, `watchers`, `doctor`), so what I scripted goes on working

## Settings
- **The app's are under `settings:` in `config.yaml`**, changed with `settings set` or by hand. Every one, with its type, default and limits, is in `contracts/settings.schema.json` and `settings list`
- **An automation's own** are `automations.<name>.<field>`, whatever triggers it. They're kept with the automation, changed with `settings set`, and win over its file

## Automations' files
- **A prompt** is a Dotprompt file, with the app's own fields as `autonomator.<field>`. An unknown field, invalid YAML or an empty file is refused
- **A program** is a folder with `automation.yaml`, read strictly
- **What sets it off** is `schedule` (cron, local time) or `on` (a stream, and one of its event types); with neither it runs only by hand
- **What it relies on** is `relies-on`, a list of automations' names
- **Names** are lowercase letters, digits and dashes
- **Tools**: each tool a prompt lists must be offered by exactly one of its servers, or be named `server/tool`. The model sees the second kind as `server__tool`, the same on every backend
- **What a prompt fixes** is `autonomator.fixed`: for each of its servers, arguments and their values. Every tool it lists from that server must take them, and the server gets them as ordinary arguments
- **Inputs of every prompt**: `today`, `now`, `since` (the start of the previous workday) and `trigger`, worked out from the time the run is for, and its parameters; on events, `event` and `events` too
- **The outcome contract**: a prompt says what done means and the only cases of nothing to do, and can name writes that must have succeeded. One without it can't be added; one already there runs, with a warning

## Running a program
- **Its environment is only this**: a `PATH` fixed for the OS, `HOME`, `TMPDIR`, the desktop session's display, its secrets under the names it chose, and:

| Variable | What |
|---|---|
| `PA_TRIGGER`, `PA_FOR`, `PA_RUN_ID` | What set it off (`schedule`, `manual`, `backfill`, `catch-up`, `event`), the time it's for, and the run's ID |
| `PA_RESULT` | A file whose first line is the run's reason |
| `PA_NOTIFY` | A file with a notification per line, as JSON: `title`, `body`, `url`, `urgent`, `acknowledge`. A bad line is noted without failing the run, and a dry run sends none |
| `PA_APP`, `PA_CONFIG` | The app's executable and config file, so it can run the CLI |
| `PA_CURSOR`, `PA_STREAM` | For a stream: its saved cursor and its name |

- **Windows adds** the variables its own programs need, and its `PATH` is the system's and mine
- **On an event** its stdin is the event, as one JSON object
- **A dry run** adds `--dry-run` for a program that writes
- **Exit 0 is success**. On another code the reason is `PA_RESULT`'s line, or the last line it printed
- **Stopping** asks it to end, and kills it after its `stop-grace` (5 seconds unless given, 10 minutes at most). Everything it started ends with it, and nothing it runs outlives the daemon, even if the daemon crashes
- **Output kept**: the first and last 32 KiB

## Streams and events
- **`stream.yaml`** is read strictly. Its `mode` is `poll` (every minute unless it says, at least 5 seconds apart) or `live`
- **It prints JSON lines**: an event, `{"id", "type", "at", "data"}`, of which `id` and `type` are required, or `{"cursor": "..."}`, handed back at its next start. A line is at most 1 MiB, and one poll's output 16 MiB
- **An event is handed on at most once**: an ID isn't taken again for 7 days, among the stream's last 5,000
- **A failed poll** drops its events and cursor, so the next one reads them again. A live stream that ends is started again, waiting longer each time, up to 5 minutes
- **Events that wait**: up to 50 behind a run, or the latest 100 for a prompt that takes them in batches
- **An event is outside data**: a prompt gets it inside a block that says so, escaped so it can't close the block
- **Pings** are taken at `http://127.0.0.1:<port>/ping/<id>`, by `GET`, `POST` or `HEAD`. The ID is kept with the other secrets and never logged. The port is `pings.port`, or one worked out from the config file's path

## Apps the automations need
- **`app.yaml`** names three scripts: `running` exits 0 when the app is running and 1 when it isn't, and anything else, or 10 seconds without an answer, is an error. `start` and `stop` open and quit it. An app I trust is asked every 30 seconds whether it runs, used or not, and every second for up to 20 seconds after the app opened or closed it
- **Never opened or quit twice at once**, and never quit while something uses it

## Permissions
- **The ones that can be declared**: `input-monitoring`, `accessibility`, `screen-recording`, `notifications`, `full-disk-access`, `calendars`, `contacts`, `reminders`, `microphone`, `camera`, `automation`. Any other is refused
- **macOS grants them to the app**, not to the program that asks, so the core is signed as the app. Full disk access and automation can't be read there, and are shown as not checked

## Plugins
- **In `plugins/<name>/plugin.yaml`**: a local `command` or a remote `url`, with what it needs to sign in; or only `accountOf`, another account of one. The folder's name is the plugin's
- **Secrets are only named there**, as `{secret-key}`; the values are in the secrets store
- **A tool that doesn't declare `readOnlyHint` is a write**. A plugin that runs a file of its own folder must annotate every tool; for another server it's a warning
- **The trial before one is added** wants tools with valid schemas. There, and in a run, one that doesn't answer within 90 seconds has failed
- **A command given relative to the folder** stays inside it, and `plugins add --dir` refuses a folder with a link that points outside it
- **Trust covers** its `plugin.yaml`, its command when that's in the folder, and each script its `args` name there (a file with a script's extension, or none); for an account, its plugin's too. A change to one, or a link that leads elsewhere, takes the trust away. The modules a script loads and the data it writes aren't covered

## Datasets
- **`dataset.yaml`** is read strictly: a `version`, and under `files` each kind of file, with its `path`, its `schema` (JSON Schema) and how long to `keep` it: `forever`, or a time of at least an hour. A schema keyword that nothing would check is refused
- **`migrate`** is the script that converts an earlier version's files. It's given that version's number, runs in a folder with a copy of them, and has an hour. What it leaves has to fit
- **What uses one** names it under `datasets`, in `automation.yaml` or `plugin.yaml`; an account uses its plugin's
- **Its files are JSON**, at most 512 KB each, aged by their modified time and reached by `autono datasets files`
- **A local plugin is given `PA_APP` and `PA_CONFIG`**, as a program is, so it can run the CLI

## Templates
- **A template is a prompt file, or a folder with `template.yaml`** and one description file, which decides what it installs. What that file names is what comes with it. The folders above it are its tags, and `projects/<project>/` makes it that project's
- **One can have a build**, run as it's installed
- **Whether one changed** is judged by its content, not its version
- **An app's own templates are checked** by `autonomator.CheckTemplates`: each loads, renders, and has what it needs

## Model backends
- **`claude-code` and `codex` run the CLI I have installed**, without its own setup: none of my MCP servers, hooks, memory or project settings, and no API key from the environment
- **CLI versions**: one too old to work with is a problem that says how to update it; what the app knows of a CLI is kept per version, so a newer one goes on working as the last it knows
- **In `providers/<name>.yaml`**: for a model API, its `url`, and optionally the `model` for prompts that name none and a `description`. One on Anthropic's API holds its budgets too; any other, the `context` it holds, the `app` that serves it and how long it keeps the model loaded (`keep-alive`). `claude-code` holds its usage limit, and `codex` only a description
- **A model API's key** is stored for its provider and its server's address, so it's only ever sent there. An OpenAI-compatible server needs none unless it asks
- **Effort, folder instructions and structured results** work on each backend as far as it supports them; what one doesn't support is a problem before the run, or said in its settings
- **A tool call may take an hour**; the run's timeout is what ends it. Ending a run ends its CLI, what the CLI started, and its calls

## Usage limit
- **`claude-code`**: `usage-limit`, a share of the plan's 5-hour and weekly usage, read from Claude Code without spending tokens, at most every 10 minutes, and never saved, so a start asks again. If it can't be read, runs go ahead, and setup offers to read it from Claude Code's status line, keeping the one I had
- **`api` on Anthropic's API**: dollars per window and per week, from each run's tokens and a price table. A run on a model with no known price isn't counted, and says so

## Runs
- **Dry runs** hold back every tool not marked read-only and record what it would have sent. An agent CLI gets only its read-only tools. They leave no history
- **Records** keep the inputs, each tool call with its arguments and result (4 KiB a call, 64 KiB a run), tokens, the final text, or a program's output. What looks like a secret is removed before anything is saved
- **Timeout**: 20 minutes unless it says, from when the run starts, not while it waits. One still going 5 minutes past it is shown as stuck
- **After sleep**, nothing starts for 15 seconds, for the network
- **Put on record before it begins**: a crash never runs the same occurrence twice, and a run that the daemon was stopped in is failed as interrupted, also one whose end couldn't be put on record in time. One that hadn't begun runs at the next start. Once runs can be put on record again, what waited for that goes on by itself

## Notifications
- **`notify_me(title, body?, url?, urgent?, acknowledge?)`** is the tool, given to a prompt that lists it; programs use `PA_NOTIFY`
- **Frontends deliver them**: they list those pending, show them, and mark them delivered. Where notifications aren't allowed yet, they stay pending, and one already acknowledged is never shown

## The daemon
- **Kept running by the OS**, one per data folder
- **Commands reach it over a socket** only I can open
- **It judges the status at every change**, and at least every 30 seconds
- **Its log** has a line for each change of a node's status. When something new turns red, it also says what led to it: what changed first, the evaluators it went through, with times and what each made of it, and which notifications it reached. Beyond the problem itself, it holds nothing of what a run read or wrote. On macOS and Windows it's kept to 10 MiB and one older file; on Linux it's in the journal

## Sign-ins and secrets
- **Kept in the OS's store**: the Keychain, the Secret Service or the Credential Manager. A server's are in `secrets.json`, which only I can read (`0600`)
- **A store per config file**: the config file at its usual path keeps its secrets under the app's name, and any other under that name and its own path, so a second daemon never reads or deletes mine. Which one it is goes by the path as written: a link to the usual file is another file. The daemon judges it, and a command follows the daemon
- **Never in config, in a command's arguments or in logs**. They're typed in the terminal, or on a page on my own machine
- **OAuth** uses PKCE, and two processes never refresh the same sign-in at once
- **A secret that can't be read is never taken for one that isn't there**: a locked keyring is said to be locked
- **A run never opens a browser**

## The app's MCP server
- **Served by the daemon on `127.0.0.1`**, over Streamable HTTP, at `/mcp`, and `/mcp/read-only` with only the tools that read. Every request needs the token in `mcp.json`, made new each time the daemon starts, and DNS rebinding is refused
- **When it can't be served**, the app is red and tells me, tries again every minute, and tells me when it's back
- **`autono mcp serve`** relays a client that speaks stdio, and stays connected through the daemon's restarts and updates
- **`autono mcp connect`** registers it with Claude Code and Codex. The daemon does it by itself for each that's an enabled provider, unless `mcp.connect` is off
- **Its tools are CLI commands**, named by their path (`automations_create`), and take the same arguments. Which ones, and what they leave to me, is in [[Spec/Requirements/Functional/Agentic Functional Requirements|Agentic Functional Requirements]]

## `autono serve`
- **What another core or the relay runs over SSH**: newline-delimited JSON on stdin and stdout. It opens no port
- **It says hello first**, with its protocol version, app, OS, and whether its key is held to reading. Another protocol version is refused as incompatible, saying which side to update
- **Requests are named commands with checked arguments**, never a command line. What each takes and answers is in `contracts/serve.yaml`
- **What it allows** is what I can do to a remote ([[Spec/Requirements/Functional/Functional Requirements#Remotes|Remotes]]), and nothing else
- **`--read-only`** allows only looking, and leaves out tool calls, inputs, output, files and what a run said
- **It sends without being asked**: its status, its lists and its notifications, whenever they change
- **A session ends once its program is replaced**, saying so: whoever holds it reconnects, to the new version

## Remotes
- **In `remotes/<name>.yaml`**: the `destination` given to `ssh`, and optionally the `command` to run there and a `description`. The file's name is the remote's. A destination with a character a shell would act on is refused
- **Through my own `ssh`**, with my config and keys, and never asking for a password
- **Watching is always read-only**; only an action asks for more

## The relay
- **A binary of its own**, `autono-relay`, for amd64 and arm64. It works with any core on the same protocol, except that the main loop, automations and evaluators views need both on the same version
- **`relay.yaml`** holds where it listens (`127.0.0.1:8470` unless I change it), the proxies it trusts, whether it pushes and updates itself, the heartbeat address, and its remotes. The folders are given by `--config` and `--state`, and it needs to write only the second
- **It reaches cores with its own SSH key and known hosts**, never mine, and prints the `authorized_keys` line a core needs
- **Pages are never cached**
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
- **macOS 14 or later**, on Apple silicon
- **Delivers notifications only once macOS allows them**, so none is lost before I answer

## The tray and the window, on Linux and Windows
- **Linux**: the desktop's own tray and notification services over D-Bus, on X11 and Wayland. GNOME shows a tray only with its AppIndicator extension; the app menu's entry opens the window without one
- **One that waits** for a command never holds up the menu

## Linux
- **A program gets the display** only if the desktop session gives it to systemd, as GNOME and KDE do

## Windows
- **Windows 10 (1809) or later, amd64**, in my own user, with no admin rights. Windows on Arm runs it emulated
- **An executable** is a file with one of `PATHEXT`'s extensions, or a `.ps1`
- **No secrets over SSH**: a session signed in with a key can't reach the Credential Manager, so sign-ins are done on the desktop
