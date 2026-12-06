Back to [[Home]]. The pages of v6: [[Spec/v6/Functional Requirements|Functional Requirements]] · [[Spec/v6/Technical Requirements|Technical Requirements]] · [[Spec/v6/Technical Decisions|Technical Decisions]]. Today's app: [[Spec/Scope|Scope]].

v6 runs my routines and hooks on more than one machine and shows them all in one place: a **core** on my desktop, and **remotes** (cores on servers, or on another desktop) that it connects to over SSH. A **relay** shows every core's status read-only on my phone, as a web app. These pages describe what v6 adds. Once it lands, its requirements move into the main spec pages and this folder goes.

## Words
- **Core**: the engine, its scheduler and the `autono` CLI, on any machine. "Backend" stays the model backend (`claude-code`, `local`, …)
- **Desktop**: a core installed as today, with its UI. Every desktop runs a core: there's no UI without one
- **Server**: a core installed with `--server`: no UI, its scheduler always running
- **Remote**: another core that my core connects to (a server, or another desktop), with the name I gave it
- **Relay**: a separate app (`autono-relay`) that runs no routines and shares nothing with a core. It connects to cores over SSH, read-only, and serves their status to a browser (a PWA) on my phone

## What v6 is
- **Servers**: `--server` installs a core with no UI that keeps running without a desktop session, signs in without a browser on the machine, and keeps secrets without a desktop keyring
- **Remotes on a desktop**: I add one or more remotes (CLI and UI). Their routines and hooks show in the same pages as mine, each remote in a section of its own. From my desktop I see their runs and can run, stop, pause and resume them; adding and trusting stay on the remote itself
- **One health, rolled up**: a remote's problems are mine. One that can't be reached, or runs an incompatible version, is red, rebooting or not
- **Notifications from remotes**: a remote's notifications (system ones, and routines' and hooks' including those to acknowledge) are shown by the desktops connected to it, not on the remote. Acknowledging one on any desktop acknowledges it for all of them
- **One backend for any API**: `api` replaces `claude-api` and `local`, its protocol following its URL (Anthropic's own, or OpenAI-compatible for everyone else); old configs keep working
- **Choosing the backend at install, or none**: the installer asks which model backend to use, or none for a core that runs only programs, program hooks and watchers; `--without-claude-code` goes
- **The relay**: an app of its own, shipped as a binary for me to run as I like (examples for a container and for systemd), able only to read from cores, behind a sign-in (one admin user with a password), one page per core, each with its own status (offline, rather than red, when it can't be reached), its routines and hooks and their latest runs. Read-only

## Not in v6
- **The relay's notifications** (Web Push to my phone) and **acting from the relay** (run, stop, acknowledge)
- **Adding, trusting, editing or deleting** a remote's routines, programs, hooks, watchers or plugins from another machine
- **Remotes of remotes**: a core shows its own routines to whoever connects, never its remotes'
- **Servers and relays on macOS or Windows**: `--server` and the relay's binaries are for Linux. A Windows desktop can add remotes
- **A Windows core as a remote**: a Windows desktop's own routines and hooks can't be shown on another desktop or on the relay (its SSH server runs commands through `cmd`, which needs quoting of its own, and the Windows version is experimental); planned for a v6.x release
- **More than one relay user**: v6 has one admin; users who each see some cores come later
- **Securing the network**: how my cores and my relay reach each other (a tailnet, a VPN, port forwarding) and HTTPS in front of the relay are for me to set up. The app does what's within its own reach: nothing listens beyond the machine unless I say so, host keys are never accepted silently, the relay's access is read-only and behind its own sign-in

## Build order
1. **Servers**: `--server`, secrets in a file, sign-ins without a browser
2. **`autono serve`**: a core's session over stdio (the requests, the status stream, the version handshake, `--read-only`)
3. **Remotes in the core**: the remotes config and commands, connections from the daemon, qualified names, remote rows in lists, health roll-up, remote notifications and acknowledging them
4. **The backends**: one `api` backend; the installer's question, backend `none`
5. **Remotes in the frontends**: the Remote sections, adding a remote in Settings, the status's remote reasons, on macOS, Linux and Windows
6. **The relay**: its own app (its SSH client, config and commands), its sign-in, its web server and PWA, its binaries and the examples for running it
7. **The guides**: a server, remotes, the relay, and what I set up myself (SSH keys, a restricted key for the relay, the network, HTTPS in front of the relay)
