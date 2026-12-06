Back to [[Home]]. See also [[Spec/v6/Scope|v6 Scope]], [[Spec/v6/Technical Requirements|v6 Technical Requirements]]. Why: [[Spec/v6/Technical Decisions|v6 Technical Decisions]].

## Installing
- **Two kinds of core install**: a desktop (as today, with no flag) and a server (`--server`). The kind is chosen at install and kept through updates; installing another kind over one replaces it
- **A server** has the CLI and the scheduler, but no tray, window or menu bar app. Its scheduler runs as a service that starts with the machine. `setup` runs in the terminal, with the steps a server needs (no start-at-login, notifications or permissions steps).
- **A relay** is an app of its own, not a core: its own binary (`autono-relay`), installed by the same install script with `--relay`, which installs only the relay, nothing of the core (a machine can have both, installed apart). Running the script again with `--relay` updates it. How it runs (a container, a systemd unit, a user of its own) is mine to choose; the release's examples show each (see [[#Kept harmless]]). Its `setup` asks for its cores, the address to serve on, and the admin's name and password
- **Platforms**: servers and relays on Linux (amd64, arm64); desktops on macOS, Linux and Windows (experimental), all of which can add remotes
- **Choosing the model backend at install**: the installer asks which backend routines run on (`claude-code`, `codex`, `api`) or **none**, for a machine that only runs programs, program hooks and watchers; it's the same question setup asks, Claude Code first; it checks only what the choice needs (Claude Code or Codex installed, at the version it names) and records it as the `backend` setting. On an update it keeps the setting and asks and checks nothing. With no terminal to ask in (`--yes`, a pipe), it asks nothing and checks nothing: setup's backend step, or `settings set backend …`, chooses later. There's no `--without-claude-code`
- **No model at all** (backend `none`): setup asks for no backend or sign-in to one; LLM routines and prompt hooks can't be added, installed from templates or run (saying the install has no model backend); templates offer only programs, program hooks and watchers. Setting a backend later turns LLM routines on, with nothing reinstalled
- **One backend for any API** (`api`): routines run on a model API with my key, whoever serves it: Anthropic's, OpenAI's, or any OpenAI-compatible server, hosted or on my machine (Ollama, vLLM, DeepSeek, Kimi…). It replaces `claude-api` and `local`; an existing config using either keeps working as `api`, with nothing to change

## A server
- **Runs without me**: its scheduler doesn't need me logged in, a desktop session or a display
- **Signing in without a browser**: `auth login` on a server prints the address to open. I open it in a browser on any machine, and paste back the address the sign-in ended on (or the code it shows). Typed keys and tokens work as on a desktop
- **Secrets without a keyring**: a server keeps its secrets in a file only I can read, since a server has no desktop keyring
- **Checked by `doctor`**: the secrets file readable only by me, and the config folder only by me; looser permissions are a problem, with the command that fixes them
- **Shows no notifications of its own**: they wait for the desktops connected to it (see [[#Notifications from remotes]]); what it made stays in `notifications list`
- **Managed in its own terminal**: adding, trusting and editing its routines, programs, hooks, watchers and plugins is done there, over SSH, with the same commands as on a desktop

## Remotes
- **Adding one** (`remotes add <name> <ssh-destination>`, or Settings › Remotes): a name I choose (lowercase letters, digits, dashes) and an SSH destination, as my own `ssh` would take it (`user@host`, a host from my SSH config). It's checked before it's saved: reachable, an `autono` there, a compatible version. A host my SSH doesn't know yet, or whose key changed, isn't accepted: it says to connect with `ssh` once myself. It prints the `authorized_keys` line that limits a key to what a remote's connection needs (mine to use if I want; the relay's own `remotes add` prints the read-only one, which it requires)
- **Listing, checking and removing** (`remotes list`, `remotes check [<name>]`, `remotes remove <name>`): each with its state (connected, unreachable, incompatible), its version, and since when
- **Any core can be a remote**: a server, or another macOS or Linux desktop that SSH can reach; a Windows core can't (it's experimental, and its SSH server runs commands through `cmd`), though a Windows desktop can add remotes. What a core shows to another is its own routines, hooks, runs and notifications, never its remotes'
- **I set up the access**: SSH keys, the network between my machines and how the remote runs `autono` over SSH are mine to arrange; the app uses my SSH as it is
- **Who can use a remote**: whoever can SSH in as the user the core is installed under (no root, no other port, no accounts). A key restricted to `serve` can read and act (run, stop, pause, resume, fire, acknowledge) but not add, trust, edit, sign in or read secrets; one restricted to `serve --read-only` can only read. One core serves several clients at once, each key with its own access

## Remote routines and hooks
- **Same pages, their own section**: in the CLI and the UI, Routines and Hooks list mine first, then a **Remote** section per remote, under its name. A remote that can't be reached shows its rows as last seen, marked as such
- **Named with their remote**: `<remote>:<name>` (`homelab:daily-report`) wherever the CLI takes a routine or hook. Lists take `--remote <name>` (only that remote) and `--local`
- **What I can do from here**: see a remote routine or hook, its settings, schedule and status; its runs and their details; run it (or dry-run it), stop it, pause and resume it; fire a hook with a sample event; export its logs. Each goes to the remote, which does it as if I'd typed it there
- **What stays on the remote**: adding, trusting, editing and deleting; sign-ins; settings; templates; plugins. The UI shows these as unavailable for a remote row, saying to do it on the remote
- **Trust is the remote's**: a remote routine that isn't trusted can't be resumed from here. Resuming one that is trusted is only resuming

## Notifications from remotes
- **Shown by the desktops connected to it**: a remote's notifications (system ones, and those its routines and hooks send, including ones to acknowledge) appear on every desktop connected to it, as that desktop's own notifications, saying which remote they're from. Clicking one opens what it's about on that remote (its run, or its link)
- **In the Notifications screen**: a remote's notifications are listed with mine, each labelled with its remote, and filtered as mine are; the newest and those waiting are there at once, and older ones load from the remote as I scroll, with how many more there are
- **Acknowledging** one from a remote (its button, opening it, `notifications ack <remote>:<id>`) acknowledges it on the remote, so it's acknowledged on every desktop connected to it
- **While unreachable**: a remote's notifications aren't shown at all while my desktop can't reach it (its status is red, saying so); when it reconnects they're back, and those made in between aren't shown as desktop notifications

## Status
- **Remotes roll up**: the status dot and `doctor` cover my remotes as well as my own routines and hooks. A remote that's red makes mine red, and one that needs acknowledgement makes mine yellow; red wins, whoever it comes from
- **Unreachable is red**: a remote I can't reach (rebooting or not), or one whose version isn't compatible with mine, is red, with a reason naming the remote and what's wrong
- **Reasons say which remote**: a remote's reasons are listed under its name, each opening what it's about on that remote
- **Within seconds**: a change on a remote that's connected shows on my desktop within seconds; one that can't be reached is red within a minute

## The relay
- **One page per core**: each core it connects to (servers and macOS or Linux desktops alike; not a Windows desktop, which can't be a remote) has its own section, with its own status: green, yellow, red, grey, or **offline** when the relay can't reach it, with when it was last seen. Cores are never pooled into one status
- **What it shows**: each core's routines and hooks with their status, schedule in words and last run; a routine's or hook's latest runs; a run's outcome, reason and result (never its tool calls, logs or files). Updated within seconds while the page is open
- **Read-only**: no running, stopping, pausing, acknowledging or signing in
- **Yellow on the relay**: a core waiting for an acknowledgement shows yellow, with a hint (a tooltip) that the relay can't acknowledge: acknowledging the notification on another client (a desktop) clears it. What's waiting isn't shown
- **On my phone**: a web app I can add to my home screen (a PWA). Nothing is installed on the phone
- **Signing in**: one admin user, with a name and a password set in `setup` and changed with `autono-relay password`. Every page but the sign-in page needs me signed in; I stay signed in on a device for 30 days, or until I sign out or the password changes
- **Who can reach it is mine to decide**: the relay serves on the address I give it (only this machine unless I say otherwise). Putting HTTPS in front of it and keeping it off the open internet (a tailnet, say) is mine to set up; giving it an address beyond this machine warns that, without HTTPS in front, the password crosses the network readable

## Kept harmless
If the relay is taken over, it can do no more than read what it already shows.
- **Divorced from the cores**: it shares no process, files, user or code with a core, even on the same machine; it reaches every core, a local one included, only over SSH
- **Read-only, enforced by the cores**: each core decides what the relay's key may do, through the key's `authorized_keys` line, which fixes the command to `serve --read-only`. The relay refuses a core whose session isn't read-only, so a key that could do more is never used
- **Confined as I run it**: the examples run it as a non-root user that can write only its state, with its program and config read-only; it never updates itself and says when an update is available
- **Nothing worth stealing**: it holds no core's secrets or sign-ins, only its own SSH key and its users' password hashes
