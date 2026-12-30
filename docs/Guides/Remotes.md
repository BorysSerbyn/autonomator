Back to [[Home]]. See also [[Guides/Installing a server|Installing a server]], [[Guides/The menu bar app|The menu bar app]].

A **remote** is Autonomator on another machine (a server, or another macOS or Linux desktop) that your desktop connects to over SSH. Its automations show in the same pages as yours, its problems in your status dot, and its notifications on your desktop.

## Before you add one
- **Versions that speak the same protocol** on both: a remote on another shows as incompatible until the older one updates (each install updates itself; `autono update` does it now). The remote can be another app built on the same engine (its name shows with its version), unless `remotes.other-apps` is off
- **SSH from your machine to the remote with a key**, with no password or prompt: the daemon runs `ssh` as you, with your SSH config (`~/.ssh/config`), keys and agent, and can't answer questions. A key with a passphrase works only through an SSH agent the daemon can reach
- **The remote's host key known**: the app never accepts a new or changed one for you. Connect once yourself and check it:

```sh
ssh me@homelab.local
```

If you have no key yet, `ssh-keygen -t ed25519` makes one and `ssh-copy-id me@homelab.local` puts it on the remote. How your machines reach each other (the same network, a tailnet, a VPN) is yours to set up; nothing listens on a new port.

## Add a remote
```sh
autono remotes add homelab me@homelab.local
```

Or **Add…** on the **Remotes** line in **Settings**, whose form then shows the line for the remote's `authorized_keys`. The name is yours (lowercase letters, digits, dashes); the destination is anything your `ssh` takes (`user@host`, or a host from your SSH config). It connects before saving: it must find the app there, on a compatible version. When `autono` isn't on the `PATH` an SSH command gets on the remote (`~/.local/bin` often isn't), give its path:

```sh
autono remotes add homelab me@homelab.local --command ~/.local/bin/autono
```

Another app needs `--command` with its own command, which isn't `autono`.

Each remote is a file, `remotes/<name>.yaml` in the data folder (`autono paths` shows where), with its `destination` and, when given, its `command`. One you put there yourself is followed without the first check, an edit is taken in, and deleting it removes the remote; `autono remotes --help` says what goes in one.

```sh
autono remotes list                 # each remote, its state and version
autono remotes check [homelab]      # connect now and say how it answered
autono remotes remove homelab       # forget it (nothing changes on the remote)
```

`remotes check` connects from your shell, not the daemon: when the daemon can't use your key because it has no SSH agent, `autono status` says so on the remote.

## Limit what the key can do
Anyone who can SSH in as the user the remote is installed under can use it: there are no accounts of the app's own. To keep the key your desktop uses from doing anything else on the remote, `remotes add` prints the options that limit it, such as:

```
restrict,command="/home/me/.local/lib/autonomator/bin/autono serve"
```

Put them at the start of the key's line in the remote's `~/.ssh/authorized_keys`:

```
restrict,command="/home/me/.local/lib/autonomator/bin/autono serve" ssh-ed25519 AAAA… me@laptop
```

- **`serve`** (full access): see everything, and run, stop, pause, resume, fire and acknowledge; never add, trust, edit, sign in or read secrets
- **`serve --read-only`**: only see routines, hooks, streams, runs and notifications, without runs' tool calls, logs or files, and acknowledge nothing

A key limited this way can't open a shell any more, so give the remote a key of its own and keep yours for logging in, with a host of its own in `~/.ssh/config`:

```
Host homelab-autono
  HostName homelab.local
  User me
  IdentityFile ~/.ssh/autono
  IdentitiesOnly yes
```

then `autono remotes add homelab homelab-autono`. Each key has its own access, and one remote serves several desktops at once.

## Its routines and hooks
In the app, Automations lists yours first, then a section per remote, under its name. A remote that can't be reached shows its rows as it last saw them, marked as such.

In the CLI, a remote's routine or hook is `<remote>:<name>`:

```sh
autono automations list                      # yours, then each remote's
autono automations list --remote homelab     # only homelab's (--local: only yours)
autono run homelab:daily-report --dry-run
autono stop homelab:daily-report
autono automations pause homelab:daily-report
autono automations fire homelab:new-mail --event sample.json --dry-run
autono runs homelab:daily-report          # its runs, asked of the remote
autono automations logs homelab:daily-report
```

Each is done by the remote, as if you'd typed it there; a run you start keeps going if your laptop sleeps. Adding, trusting, editing and deleting routines, hooks, streams and plugins, sign-ins, settings and templates stay on the remote: do them in its own terminal (`ssh -t homelab`). The app shows them as unavailable on a remote's rows. A routine that isn't trusted there can't be resumed from here.

## Its status
A remote's problems are yours: one that's red makes your dot red, and one waiting for an acknowledgement makes it yellow. Its reasons are listed under its name, each opening what it's about. One about the remote's own app (its setup, its updates) opens the remote in Settings, where its problems are listed with their fixes.

**Unreachable is red**: a remote you can't reach (rebooting or down), one on an incompatible version, or one whose daemon isn't running is red within a minute, with a reason saying which and why. `autono doctor` lists each remote's problems with yours (`--local` leaves them out); for one that can't be reached, try `ssh` to it yourself, then `autono remotes check <name>`.

**Windows can't be a remote yet**: a Windows machine is refused as incompatible. A Windows desktop can add remotes.

## Notifications from a remote
A remote's notifications (a failed run, an update, and what its routines and hooks send, including those to acknowledge) appear on every desktop connected to it, saying which remote they're from; clicking one opens what it's about on that remote, and one about the remote's own app, an update included, opens the remote in Settings. The Notifications screen lists them with yours, labelled with the remote: all it had when your desktop connected, and each since, kept as yours are.

Acknowledging one (its button, opening it, or `autono notifications ack homelab:<id>`) acknowledges it on the remote, so it's gone from every desktop connected to it. `notifications ack --all` acknowledges only yours; **Acknowledge All** in the Notifications screen acknowledges every waiting one it lists, each on its own core.

While a remote can't be reached, its notifications stay listed as they were; when it's back, those made in between are listed but don't pop up.
