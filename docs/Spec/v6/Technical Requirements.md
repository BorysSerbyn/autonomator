Back to [[Home]]. See also [[Spec/v6/Scope|v6 Scope]], [[Spec/v6/Functional Requirements|v6 Functional Requirements]]. Why: [[Spec/v6/Technical Decisions|v6 Technical Decisions]]. Today's: [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]].

## Install kinds
- **`install.env` records the kind** (`INSTALL_KIND`: `desktop`, `server`, `relay`); the installer takes `--server` or `--relay`, and `update` keeps the kind it finds
- **A server** gets the CLI and the scheduler's systemd user unit, no tray, windows app or autostart entry; lingering stays mine to turn on, as today, and the installer gives the command. `login-items` covers the scheduler only
- **A relay** is installed by root (`sudo`, the only kind that is): the system user `autono-relay` (no login shell, home `/var/lib/autono-relay`), the binary in `/opt/autono-relay/` (owned by root), its config in `/etc/autono-relay/` (root's, readable by the relay's group), its state (sessions, kept remote state) in `/var/lib/autono-relay/`, and a systemd system unit for `autono relay serve` running as that user; no scheduler unit. `routines`, `hooks`, `run` and the other commands that need a scheduler say a relay runs none
- **`setup`** takes its steps from the kind: a server skips start at login for a frontend, notifications and permissions; a relay's steps are its remotes, `relay.listen` and its admin
- **The installer's backend question** (`install.sh`, `install.ps1`): on a fresh install with a terminal, once the CLI is installed, the installer runs the CLI's own backend question, the one setup asks (the app's backends in the setting's order, `claude-code` first, then `none`); the CLI checks what the choice needs (Claude Code or Codex at the version the newest implementation names) and records it. An install whose `backend` setting is already set (an update, a reinstall) asks and checks nothing, so an update never demands a newer Claude Code or Codex than the engine still runs. Without a terminal, or at end of input, nothing is chosen. `--without-claude-code` is removed
- **The `api` backend** replaces `claude-api` and `local` (both stay accepted as aliases of `api`): under `local`, `llm.local.*` settings become `llm.api.*` (with Ollama's URL when none was set); under `claude-api` they're dropped. The settings are `llm.api.url` (default Anthropic's API) and `llm.api.model`; one key per protocol (`auth login api` stores it for the URL's protocol, and keys stored before are kept). The protocol follows the URL: Anthropic's API speaks its own (prompt caching, list prices for the `llm.budget.*` budgets; no efforts), any other URL the OpenAI-compatible one (efforts `none`, `low`, `medium`, `high`; no list price, so no budget). Everything runs on the one URL: a routine's model runs as named when its prefix is the URL's protocol (`anthropic/` on Anthropic's; `openai/`, `local/` elsewhere) or it has none and `llm.api.model` is empty; otherwise `llm.api.model` replaces it. A model whose name has a slash is written `openai/<org>/<model>`
- **Backend `none`**: a value the `backend` setting gains. `routines create`, `hooks create` with a prompt, `templates install` of an LLM routine or prompt hook, and `run`/`start` of one fail before anything runs, naming the setting; the daemon doesn't schedule them (they show as can't be scheduled, with that reason, only if some exist); `doctor`, `routines check` and setup's steps don't ask for a model backend or its sign-in; `templates list` leaves out what needs a model

## Secrets on a server
- **`secrets.Store` gains a file store**: `secrets.json` in the config folder, mode `0600` in a `0700` folder, written atomically; one entry per key, as the keyring's items are
- **Chosen by the kind**: a server always uses it; a desktop keeps the Keychain, the Secret Service or the Credential Manager
- **Tests and redaction** treat it as the other stores: values are never printed, and the file is never in exported logs
- **`doctor`** checks the file is `0600` and the config folder `0700` (area `secrets`), with the `chmod` that fixes it

## Sign-ins without a browser
- **`auth login` on a server, or with `--no-browser` anywhere,** prints the authorization address instead of opening it, and reads from the terminal the address the browser was sent to (the `localhost` redirect that failed to load, from which it takes the code and state) or the code the provider shows; PKCE and the state check are as today
- **Typed keys and tokens** are as today
- **Through the MCP server** (`auth_login`), a server refuses an OAuth sign-in and says to run `auth login <name>` in its terminal: there's no terminal to paste into

## `autono serve`
- **A core's session over stdio**, for another core to run through SSH: `ssh <destination> autono serve`. One long-lived process per connection
- **Framing**: newline-delimited JSON messages both ways; requests carry an `id`, answers the same `id`; the core also sends events unasked
- **Handshake**: the first message from `serve` is `hello`: the app's name, its version, the serve protocol version (`protocol`, an integer), whether it's read-only, when the session started, and whether the core's scheduler is running (`schedulerAlive`, judged by `serve` on its own clock). A client takes only its own app and protocol version; another is `incompatible`
- **A scheduler that isn't running** on a connected remote is `error`, with a reason; `serve` sends an event when it starts or stops
- **Requests are CLI commands**: a command and its arguments (never raw argv), checked and turned into argv as the MCP server's tools are, for one of the commands `serve` allows, run as the CLI would with `--json`, answered with its JSON, its exit code and its error text. The answers are the existing contracts, so a remote's rows are the same types as mine
- **What it allows**: status; routines, hooks, watchers and runs (`list`, `show`); `notifications list`, `window`, `ack` and `open`; `run` and `run --dry-run`; `stop`; `routines pause` and `resume`; `hooks pause`, `resume`, `fire --dry-run` and `fire`; `routines logs` and `hooks logs` (the zip sent as base64). Nothing that adds, trusts, edits, deletes, signs in or changes settings
- **`--read-only`** allows only status, the `list` and `show` commands, `runs` and `runs show`, and leaves out of their answers what the relay never shows: a run's tool calls, its log and its files. `hello` says it's read-only; it's what the relay's connections use
- **Events**: `status` (the whole of `run-status.json`) whenever it changes, and `notification` whenever its notification window (what `notifications window` answers) changes; a `ping` every 15 seconds
- **Only its own**: what `serve` answers and sends is the core's own routines, hooks, runs and notifications; a core's remotes are never served
- **A run outlives its session**: `run` through `serve` starts the run detached on the remote and answers once it has started, so a session that drops (my laptop sleeping) doesn't stop it. A dry run (`run --dry-run`, `hooks fire --dry-run`) is answered in the session instead, with its result: it changes nothing, so a dropped session loses nothing
- **Resuming an untrusted routine** fails as it does in the core's own CLI

## Remotes in the core
- **Config**: `remotes.<name>` with `destination` (what `ssh` is given) and `command` (default `autono`, for a remote where it isn't on the PATH an SSH command gets). Names as plugins': lowercase letters, digits and dashes
- **`remotes add <name> <destination> [--command <path>]`** connects once before saving: the handshake must succeed and be compatible. `ssh` runs with `StrictHostKeyChecking=yes`, so an unknown or changed host key fails with a message to run `ssh <destination>` myself. It then prints the `authorized_keys` options that limit a key to the connection (`command="<command> serve"` or `serve --read-only` for a relay, with `restrict`). `remotes remove`, `remotes list [--json]` (name, destination, state, version, `since`, `lastSeen`), `remotes check [<name>]`
- **Connections are the scheduler's**: the daemon keeps one `serve` session per remote, through the system's `ssh` (`ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o ServerAliveInterval=15 <destination> <command> serve`), so my SSH config, agent and keys apply as they are. A dropped session is retried with backoff, from 2 seconds up to 30
- **States**: `connected`, `unreachable` (no session, or no event or ping for 45 seconds), `incompatible` (another protocol version)
- **The remote's latest state is kept** in `remotes/<name>.json` beside run status (its last `status`, its routine and hook rows, `lastSeen`), so lists show last-seen rows while it's unreachable
- **Actions open a session of their own**: a command acting on a remote routine, hook or notification (`<remote>:<name>`: run, stop, pause, resume, fire, show, logs, ack, open) opens a short `serve` session to that remote (handshake, one request, close) and answers as the remote did, so it works whether or not the scheduler runs. Lists and statuses never open one: they read what the daemon's sessions keep
- **Lists**: `routines list --json` and `hooks list --json` give mine and every remote's rows (from what the daemon keeps), a remote's with `remote: <name>` and `remoteState`; `--remote <name>` and `--local` filter. A qualified name is unambiguous: routine and hook names have no `:`
- **Runs stay where they ran**: each core keeps its own run history, and nothing of a remote's history is copied or cached. `runs` lists mine; `runs --remote <name>` or `runs <remote>:<routine>` asks that remote, in a session of its own
- **Runs come a page at a time**: `runs` returns at most `--limit` runs (default 50), newest first, and takes `--before <run id>` for the page after; its JSON says whether there are more (`more`) and the ID to continue from (`next`). The same paging goes through `serve`, so a remote's history is never sent whole

## Health with remotes
- **`run-status.json` gains `remotes`**: one entry per remote, its `state`, `health` (its own `run-status` health, or `error` when it isn't `connected`), `lastSeen`, and its reasons
- **Rolling up** (`runstatus.overall`): every remote's health is taken with my own: `error` from anywhere is `error`, then `attention`, then `ok`; `none` only when nothing anywhere is enabled. Red wins whatever came first
- **Reasons**: a remote's reasons carry `remote: <name>`; one that's unreachable or incompatible has a reason of its own (the remote, its state, since when, and for `incompatible` the two versions)
- **`doctor`** checks each remote (area `remote`): reachable, compatible, and the remote's own `doctor` problems, run through its session

## Notifications from remotes
- **Who keeps what**: whether a notification is acknowledged is kept by the core that made it, so every client sees the same; each client keeps only how far it has shown a remote's notifications
- **A mirror, never edited**: the daemon keeps a snapshot of a window of each remote's notifications in `remotes/<name>.notifications.json`: the newest 50, the oldest 50 waiting to be acknowledged, and the counts of all and of waiting ones. On connecting, and whenever a `notification` event arrives, it fetches that window again and replaces the snapshot whole; it never merges or changes it. A snapshot is never kept stale: when the remote can't be reached, or a fetch fails, the snapshot is deleted, and the remote's notifications are absent until the next fetch succeeds
- **Shown up to here**: per remote, the daemon keeps what has been offered to my frontends: the session's start, and the IDs delivered since that are still in the snapshot. `notifications list --pending` gives a remote's notifications in the snapshot made after the session's start and not delivered; so nothing made while unreachable pops up. Frontends mark them delivered as today (`notifications delivered <remote>:<id>`); an ID not in the snapshot is an error
- **Listing**: `notifications list --json` gives mine and every remote's snapshot, a remote's with `remote: <name>` and qualified IDs; filters and order as today; each remote's counts (all and waiting) are in run status. A snapshot with a gap (more than 50 waiting) is listed up to the gap. Older ones of a remote are fetched from it a page at a time (`notifications list --remote <name> --before <id>`, which needs `--remote`), in a session of their own, and never kept
- **Acknowledging and opening** a remote's (`notifications ack <remote>:<id>`, `notifications open <remote>:<id>`) go to the remote in a session of their own; the snapshot changes with the remote's next `notification` event
- **The status's waiting list is bounded**: `run-status.json` carries the number waiting and the first 50 of them (`id`, `title`), on every core
- **A server records but doesn't deliver**: with no frontend, its notifications stay pending on it; its desktops' mirrors are what's shown

## Frontends
- **No remote logic in a frontend**: the macOS app, the tray and the windows app read the rows, statuses and notifications the CLI gives, and group by `remote`
- **Routines and Hooks** list mine, then a section per remote (its name and state, last seen when unreachable). A remote row offers what `serve` allows; the rest is shown disabled, saying it's done on the remote
- **Settings › Remotes**: the list (`remotes list`), add (name, destination, command), remove, and check
- **The status line and menus** take the rolled-up health as they take health today; a remote's reasons are labelled with its name

## The relay
- **`autono relay serve`**: a web server on `relay.listen` (default `127.0.0.1:8470`), plain HTTP, serving the PWA (embedded in the binary: a manifest, icons, a service worker that caches the app shell) and a JSON API
- **Its remotes** are the remotes config, each connected with `<command> serve --read-only`, by the same connection code as the scheduler's (states, backoff, kept state)
- **API**: `GET /api/cores` (each core: name, state, health, `lastSeen`, summary), `GET /api/cores/<name>/routines`, `/hooks`, `/runs`, `/runs/<id>`, all read-only, and `GET /api/events` (server-sent events: a core's state or status changed)
- **A core's health on the relay** is its own: `offline` instead of `error` when the relay can't reach it, `incompatible` for another protocol version; nothing is rolled up
- **Listening beyond the machine**: a `relay.listen` that isn't a loopback address is allowed, and `relay serve` and `setup` warn once that without HTTPS in front of it the password crosses the network readable
- **No TLS of its own**: HTTPS (which a PWA needs to be installed, except on localhost) comes from what I put in front of it

## The relay kept harmless
- **The unit is hardened**: `User=autono-relay`, `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp=yes`, `PrivateDevices=yes`, `ReadWritePaths=/var/lib/autono-relay`, `CapabilityBoundingSet=` (none), `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`, `SystemCallFilter=@system-service`, `MemoryDenyWriteExecute=yes`, `UMask=0077`; a `relay.listen` port under 1024 is refused, since it has no capability to bind one
- **Its SSH key** is its own, made at install (`/var/lib/autono-relay/.ssh/id_ed25519`, the relay's alone); `remotes add` on a relay prints its public key in the `authorized_keys` line `restrict,command="<command> serve --read-only" <key>`
- **Read-only is checked**: `remotes add` and every connection refuse a session whose `hello` isn't read-only (the key's line missing or wrong), with the line to add; read-only comes from the core's forced command, not from what the relay asks for
- **Config the relay can't write**: users (`/etc/autono-relay/users.json`), remotes and `relay.listen` are root's, readable by the relay; `relay password` and `remotes add`/`remove` on a relay need root, and re-run themselves with `sudo` when they don't have it
- **No self-update**: the relay checks for updates and shows one in its status; installing it is `sudo autono update`

## The relay's sign-in
- **Users**: `/etc/autono-relay/users.json` (root's, mode `0640`, group `autono-relay`) lists users by name, each with an Argon2id hash of the password (`golang.org/x/crypto/argon2`, a random salt per hash) and a role. v6 has one user, role `admin`, made in `setup`; the format is for more users with roles that name the cores they may see
- **`relay password`** sets the admin's password, typed twice in the terminal (at least 12 characters), and ends every session
- **Signing in**: `POST /login` (name and password) sets a session cookie: a random 256-bit token, kept hashed in `/var/lib/autono-relay/sessions.json`, `HttpOnly`, `SameSite=Strict`, `Secure` when the request came over HTTPS (itself or `X-Forwarded-Proto: https` from a proxy on a loopback address), valid 30 days from the last request. `POST /logout` ends it
- **Everything but the sign-in page and the app shell** (`/login`, the manifest, icons, the service worker's static files, none holding data) answers 401 without a valid session, `/api/events` included; the service worker never caches API answers
- **Failed sign-ins** are slowed: after 5 in a row from one address, each wait doubles from 1 second up to 5 minutes; every failure is logged with the address

## Contracts and tests
- **New contracts** in `contracts/`: the serve protocol's messages, `remotes list`, the `remote` fields on rows, `run-status.json`'s `remotes`, and the relay's API
- **The relay's sign-in is tested** against the HTTP handlers: no data without a session, a changed password ending sessions, the backoff
- **Tests never use SSH**: connections are tested against `autono serve` started as a child process over pipes, through the same interface the `ssh` transport implements
