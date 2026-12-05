Back to [[Home]]. See also [[Spec/v6/Scope|v6 Scope]]. Today's: [[Spec/Technical Decisions|Technical Decisions]].

## Decision: cores reach each other over SSH, by running the CLI there
A remote is the `autono` CLI run over `ssh`. The CLI is already the API every frontend uses, with JSON contracts, so a remote is one more caller: no new API, no accounts, no certificates and no new port. SSH brings authentication (my keys), encryption and the network I already have, and a key can be limited to one command in `authorized_keys`.

### Rejected
- **An HTTPS API on each core**: a second API to keep in step with the CLI, tokens and certificates to manage, and a new open port on a machine that runs programs and models
- **A message broker or a hosted service in between**: something else to run and trust, for what one SSH connection does

## Decision: one long-lived `serve` session per remote, not an SSH command per call
A session gives the status and notifications as they change, and keeps each call to the time of the command, not a new SSH handshake. Requests are still CLI commands, so the session adds framing and events, not another API.

### Rejected
- **`ssh host autono … --json` per call**: a handshake each time, and polling for status and notifications
- **The core's MCP server over SSH**: built for a model's tools, with no events for status or notifications, and limiting what another core may do would be harder there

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

## Decision: acknowledgement is kept by the core that made the notification; delivery by each client
Several desktops can connect to one remote, and acknowledging is about the thing I had to act on, so it's acknowledged once for all of them. It's also what's simplest: the remote already keeps it and already counts what's waiting in its health, which rolls up as is. Showing a desktop notification is about one screen, so each client keeps that itself, and a remote marks nothing delivered for its clients.

### Rejected
- **Each client keeping acknowledgements**: acknowledging on one desktop would leave the others yellow, the remote's own health couldn't count what waits, and clients would have to sync
- **Delivery kept on the remote**: the first desktop to show one would mark it delivered, and the others would never show it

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

## Decision: the relay is a core with no routines, and reads remotes through `serve --read-only`
The relay reuses the remotes config, the connection code and the contracts; what it adds is a web server. Read-only sessions mean its key, even unrestricted, can't run anything through `serve`; limiting the key to that command in `authorized_keys` keeps it from a shell too.

### Rejected
- **A separate relay app with its own way of reaching cores**: the connection code and the contracts twice
- **The relay connecting through a desktop**: a desktop that sleeps or roams would take every core with it

## Decision: the relay shows each core apart, offline instead of red
On my phone I want to see which machine is in what state. A desktop that's asleep is offline, not broken, and pooling every core into one status would hide which one needs me.

### Rejected
- **The desktop's rolled-up health on the relay**: one colour for everything, and an asleep laptop red all night

## Decision: the relay has no sign-in and no TLS of its own; reaching it safely is mine to set up
Everyone running a relay already has a way to reach their machines (a tailnet, a VPN, a reverse proxy), and each of those brings HTTPS and access control. Building accounts and certificates into the relay would duplicate them, badly. It's read-only in v6, which keeps what an exposed relay could leak to status and run results.

### Rejected
- **Accounts or passkeys in the relay**: a login system to build and secure, for what the network in front of it already does
- **TLS in the relay** (certificates from files, or ACME): certificates to manage, when Tailscale, Caddy or nginx already do it

## Decision: servers and relays on Linux only
A server is almost always Linux, and systemd is what keeps a core running there without a session. macOS and Windows servers would need their own services written and tested for little use.

### Rejected
- **macOS servers** (a launchd daemon without a session): the Keychain and permissions behave differently with no one logged in
- **Windows servers**: the Windows version is experimental
