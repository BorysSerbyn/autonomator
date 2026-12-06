Back to [[Home]]. See also [[Spec/v6/Scope|Relay Scope]], [[Spec/v6/Technical Requirements|Relay Technical Requirements]]. Why: [[Spec/v6/Technical Decisions|Relay Technical Decisions]]. The app's: [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]].

## Installing a relay
- **An app of its own, not a core**: its own binary (`autono-relay`), installed by the same install script with `--relay`, which installs only the relay, nothing of the core (a machine can have both, installed apart). Running the script again with `--relay` updates it. How it runs (a container, a systemd unit, a user of its own) is mine to choose; the release's examples show each (see [[#Kept harmless]]). Its `setup` asks for its cores, the address to serve on, and the admin's name and password
- **Platforms**: Linux (amd64, arm64)
- **Adding a core**: the relay's own `remotes add` prints the read-only `authorized_keys` line, which it requires (see [[Spec/Requirements/Functional/Functional Requirements#Remotes|Remotes]] for who can use a core)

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
