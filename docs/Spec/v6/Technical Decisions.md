Back to [[Home]]. See also [[Spec/v6/Scope|v6 Scope]]. Today's: [[Spec/Technical Decisions|Technical Decisions]].

## Decision: cores reach each other over SSH, by running the CLI there
A remote is the `autono` CLI run over `ssh`. The CLI is already the API every frontend uses, with JSON contracts, so a remote is one more caller: no new API, no accounts, no certificates and no new port. SSH brings authentication (my keys), encryption and the network I already have, and a key can be limited to one command in `authorized_keys`.

### Rejected
- **An HTTPS API on each core**: a second API to keep in step with the CLI, tokens and certificates to manage, and a new open port on a machine that runs programs and models
- **A message broker or a hosted service in between**: something else to run and trust, for what one SSH connection does

## Decision: the daemon's long-lived sessions watch; each action opens a short session of its own
A long-lived session per remote gives the status, rows and notifications as they change, without polling, and lists read what it keeps, so they cost no SSH. An action (run, stop, acknowledge) is rare and worth a handshake: opening a short `serve` session of its own, with the same client and the same version check, needs no channel between the CLI and the daemon (they share only files today), and works while the scheduler is stopped.

### Rejected
- **`ssh host autono … --json` per call, for everything**: a handshake for every list, and polling for status and notifications
- **Actions through the daemon's session, over a local socket**: a socket (and a named pipe on Windows) between the CLI and the daemon to build and secure, to save under a second per action
- **The core's MCP server over SSH**: built for a model's tools, with no events for status or notifications, and limiting what another core may do would be harder there

## Decision: run history stays on the core that ran it, and comes a page at a time
A core's run history can be large (every run, with its tool calls), and it's rarely looked at beyond the latest runs. Keeping it where it ran, and fetching a page when I look, means nothing to keep in step and nothing growing on my desktop; paging by the last run's ID stays correct while new runs arrive.

### Rejected
- **A cache of remotes' history on the desktop**: storage and syncing for what's read rarely; can come later if paging proves slow
- **Paging by offset**: a run added between pages shifts every page by one

## Decision: the installer asks for the backend, and no model is the backend `none`
Which backend routines run on decides what the installer must check (Claude Code, Codex, or nothing), so it asks, rather than assuming Claude Code and taking a flag to skip it. Running only programs is a choice about what the app runs, not how it's installed: as a value of the existing `backend` setting, `none` is one more case where the backend is already checked, and setting a real backend later turns LLM routines on with nothing reinstalled. Without a terminal the installer leaves the choice to setup instead of guessing.

### Rejected
- **A flag per backend, or `--without-claude-code`**: a flag to say what a question asks better; the old flag only skipped a check that the choice now decides
- **A fourth install kind**: a server with no model is still a server; kinds would multiply
- **Leaving the backend unset**: indistinguishable from setup not being finished, so setup and `doctor` would keep asking for one

## Decision: one `api` backend, whose protocol follows its URL
What separated `claude-api` and `local` was the protocol, not the vendor: `local` already ran on any OpenAI-compatible server, hosted or not, including OpenAI's, under a name that hid it. One backend for "a model API with my key" says what it is; the URL decides the protocol, so Anthropic's API keeps its native features (caching, thinking, prices for budgets) and everything else speaks the OpenAI-compatible protocol. Aliases and per-backend migration keep existing configs working. Everything runs on the one URL: templates name `anthropic/claude-*`, and routing those to Anthropic for someone on another API would defeat the point; a former setup mixing Anthropic with a local server for some routines picks one.

### Rejected
- **A backend per vendor** (`openai-api`, `deepseek-api`, …): one more option for every provider speaking the same protocol
- **Anthropic through its OpenAI-compatible endpoint**: one protocol, but no prompt caching or native thinking, and no reliable usage for budgets
- **Routing by model prefix across protocols** (`anthropic/` always to Anthropic): every template names an Anthropic model, so anyone on another API would have routines sent where they have no key
- **Keeping both names**: `local` keeps reading as "on this machine" when it's any server

## Decision: a remote must be the same app
Apps built on the engine differ in their plugins, templates and routine keys, so one's routines mean nothing to another. `hello` names the app, and a client takes only its own.

### Rejected
- **Any app on the same protocol**: rows and actions that look right and fail on what one app has and the other hasn't

## Decision: the system's `ssh`, not an SSH library
My SSH config (host aliases, `ProxyJump`, keys per host), my agent and my known hosts apply as they are, and I can test a destination with `ssh` myself. A library would need each of these done again.

### Rejected
- **`golang.org/x/crypto/ssh`**: no SSH config, agent forwarding or `ProxyJump` without work of its own, and a second known-hosts file to keep

## Decision: the desktop's core connects to remotes; frontends never do
The daemon holds the sessions, rolls up health and records remote notifications, and the CLI gives frontends rows with a `remote` field. The macOS app, the tray and the windows app gain sections, not logic, and the relay reuses the same connection code.

### Rejected
- **Each frontend connecting to remotes**: the same logic three times (Swift, the tray, Fyne), and three times as many SSH sessions
- **The CLI connecting on each command**: no session to watch status between commands, and a handshake per call

## Decision: an unreachable remote is red
A remote I can't reach is something that needs me, whether it's rebooting or down, and telling them apart isn't reliable. One rule (unreachable is `error`) keeps health simple; a reboot is red for a minute.

### Rejected
- **A grace period before red**: a down server hidden for that long, and one more setting
- **Unreachable as yellow, or a colour of its own**: yellow means something to acknowledge, and a fifth colour is one more thing to learn

## Decision: a remote's notifications are a bounded mirror, with a mark for what's been shown
Several desktops can connect to one remote, and acknowledging is about the thing I had to act on, so it's acknowledged once, on the remote, for all of them. Each desktop keeps a snapshot of a fixed window of the remote's notifications (the newest, the oldest waiting, and counts), fetched again and replaced whole when something changes, and one mark of how far it has shown them. Nothing is merged or reconciled, every part has a known size (the snapshot, each fetch, the status's waiting list), and older notifications are paged from the remote like run history. A snapshot that can't be refreshed is deleted rather than kept: what's shown is always what the remote last said while reachable, or nothing.

### Rejected
- **Copies kept and reconciled on each desktop**: importing, catching up, settling acknowledgements and pruning, each with its own races, for what a replaced snapshot gives
- **A numbered event log per remote**: exact, but a log to keep, compact and version
- **No local state, every list asked live**: a handshake per remote for the Notifications screen, and nothing shown while one is unreachable
- **Each client keeping acknowledgements**: acknowledging on one desktop would leave the others yellow
- **Delivery kept on the remote**: the first desktop to show one would mark it delivered, and the others would never show it
- **Expiring notifications left waiting**: it would quietly change what "needs acknowledgement" means; a remote's waiting list is paged instead

## Decision: a core serves only its own routines, never its remotes'
Serving remotes' routines would let one core reach another's through a third, make loops possible (two desktops with each other as remotes) and blur whose problem a reason is. Each client connects to each core it wants.

### Rejected
- **Remotes passed through**: loops, doubled rows and health counted twice

## Decision: a server keeps secrets in a `0600` file
A server has no desktop keyring, and the Secret Service without a session needs a keyring daemon unlocked by a password no one types. A file only my user can read is what SSH keys and most server software rely on; encrypting it with a key kept on the same disk wouldn't protect it more.

### Rejected
- **The Secret Service with a headless keyring**: a daemon to start and unlock at boot, with the password stored somewhere anyway
- **An encrypted file with a key beside it**: no protection a `0600` file doesn't already give
- **systemd credentials**: only for system services, set up as root, and not something the CLI can write to

## Decision: on a server, sign-ins print the address and take back the redirect
OAuth expects a browser on the same machine. Printing the address and reading back the redirect that failed to load (or the code shown) needs nothing set up, works through any SSH session, and keeps PKCE and the state check.

### Rejected
- **Port forwarding the callback** (`ssh -L`): one more command to know, and a port to match per server
- **Signing in on the desktop and copying the tokens over**: refresh tokens used from two machines, which providers with rotating tokens revoke

## Decision: the relay is an app of its own, sharing nothing with a core but the wire
The relay is the one part reachable from my phone, so it's the likeliest to be attacked, and a server may run it beside a core. Kept apart (its own binary, module and process, no core files, user or code), taken over it can reach a core only through what SSH and the core's forced command allow: `serve --read-only`. serve's protocol and its contracts are the whole interface, so the relay and the core change apart, tied only by the protocol number. A relay machine runs nothing that could run a model or a program.

### Rejected
- **The relay as a kind of core install** (`--relay`): the whole core on a machine that needs a web server, and the relay's process able to do what the core's code can
- **A second binary from the core's module**: the core's packages a build tag away, and the two drifting together instead of through a contract
- **Reading a core's files on the same machine**: a compromised relay with a core's state in reach, and two ways of reading a core instead of one
- **The relay connecting through a desktop**: a desktop that sleeps or roams would take every core with it

## Decision: the relay shows each core apart, offline instead of red
On my phone I want to see which machine is in what state. A desktop that's asleep is offline, not broken, and pooling every core into one status would hide which one needs me.

### Rejected
- **The desktop's rolled-up health on the relay**: one colour for everything, and an asleep laptop red all night

## Decision: the relay has its own sign-in, one admin with a password, and no TLS of its own
Each layer protects itself: the network decides who can reach the relay, and the relay decides who can read it, so a mistake in one (a port left open, a tailnet shared with someone) doesn't hand over the other. A password with a session cookie is the least that does it and works in a PWA. Users are a list with roles from the start, holding one admin in v6, so more users who each see some cores add rows, not a redesign. HTTPS stays with what's in front of the relay: everyone running one already has a way to reach their machines (a tailnet, a VPN, a reverse proxy) that brings certificates.

### Rejected
- **No sign-in, the network alone**: one layer, and one mistake in it exposes every core's runs
- **HTTP basic auth**: the password on every request, no signing out, and browsers' prompts handle a home-screen app badly
- **Passkeys**: the better sign-in, but more to build, and they need HTTPS and a stable origin before the first sign-in; they can come with more users
- **Signing in through another provider** (OAuth, the tailnet's identity): ties the relay to one provider or network
- **TLS in the relay** (certificates from files, or ACME): certificates to manage, when Tailscale, Caddy or nginx already do it

## Decision: the relay ships as a binary, and how it's confined is mine, with examples
Containers, systemd and plain users are each how someone already runs services; building one in (an image to publish, an installer that makes a system user) would choose for everyone and be one more thing to secure and release. The binary needs no root and writes only its state folder, so any of them can confine it; the examples (a non-root container with a read-only root, a systemd unit with a dynamic user and sandboxing) show the confinement I'd want. What it may ask of a core is decided on the core, by the forced command on its key, which the relay can't change; the relay checks the session is read-only before using it, so a key left unrestricted is caught at `remotes add`, not after a compromise.

### Rejected
- **A container image as the way to install it**: an image to build, publish and patch, for what a Dockerfile example lets me build myself
- **An installer that also makes a system user and a hardened unit**: root to install, and one way of running it chosen for everyone (the install script only puts the binary in place)
- **Read-only decided by the relay** (`serve --read-only` only because the relay asks): a compromised relay would ask for more
- **A restricted key as advice only**: a relay with an unrestricted key would work, and nothing would say so until it mattered

## Decision: the app guards what's within its reach, and leaves the network to me
How my machines reach each other is mine: the app can't tell a tailnet from the open internet. What it controls it keeps closed by default: the relay listens only on this machine until I give it another address (and warns when I do), a host key SSH doesn't know is never accepted for me, the relay's connections can only read, `remotes add` prints the restricted `authorized_keys` line, and `doctor` checks the files holding secrets are mine alone. Each is a default or a warning, never a block on what I chose, except the relay's read-only key (see above), where the relay's whole safety rests on it.

### Rejected
- **Accepting new host keys** (`StrictHostKeyChecking=accept-new`): convenient, and exactly how a connection to the wrong machine goes unnoticed
- **Refusing a relay address beyond this machine**: the app can't know what's in front of it; a warning says what's at stake
- **Setting up the network** (joining a tailnet, opening ports, getting certificates): decisions about my machines and accounts the app can't make for me

## Decision: servers and relays on Linux only
A server is almost always Linux, and systemd is what keeps a core running there without a session. macOS and Windows servers would need their own services written and tested for little use.

### Rejected
- **macOS servers** (a launchd daemon without a session): the Keychain and permissions behave differently with no one logged in
- **Windows servers**: the Windows version is experimental
