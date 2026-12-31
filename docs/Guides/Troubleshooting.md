Back to [[Home]]. See also [[Guides/The menu bar app|The menu bar app]], [[Guides/Routines#Read what it did|Read what it did]].

## Start with `status --check`
```sh
autono status --check
```

It shows everything the app relies on as a tree, a mark on each, and under each thing its own problems, the ones behind a red or yellow dot: the daemon, the providers, sign-ins, permissions, servers that can't be reached, streams, apps, each routine that's on (trust, settings, its last run, gaps) and your remotes. Each comes with its fix, often the command to run.

Narrower checks:
- `autono automations check [<name>]`: whether a routine would run (file, settings, servers, allowed tools), paused or not
- `autono plugins check [<name>]`: whether servers start and what tools they offer, as the daemon reads them now
- `autono auth status`: every sign-in (servers, the model API, routines', hooks' and streams' secrets), whether it's signed in, and its fix
- `autono usage`: where each provider stands against its usage limit

## Why the dot is red
The menu lists each reason; click one to open the run it's about.

| Reason | What to do |
|---|---|
| Not responding | The daemon isn't running (after **Quit**, until you open the app or log in again). Open the app, or run `autono login-items start`. `autono login-items status` shows whether it starts at login; if it keeps stopping, `autono daemon` in a terminal shows why |
| The daemon can't work | The detail says why (on hover, or in `status --check`) |
| *routine* can't be scheduled | Usually not trusted (after a change to what it can reach), a missing folder, a server that isn't added, or a required parameter without a value. The detail says which; `automations trust <name>` for trust |
| *routine* needs a sign-in | `autono auth login <server>` |
| *routine* or *hook* needs a permission | A plugin, program or stream it uses needs something macOS hasn't allowed the app (Input Monitoring, Notifications, …). `autono permissions request <permission>` asks macOS; if it asked before, turn it on at the System Settings address the command prints. `autono permissions list` shows what needs what. "Not checked yet" means the daemon hasn't run yet |
| *routine* or *hook* doesn't run | Something it needs is red, and nothing runs over that: a sign-in, a plugin, a provider, a dataset, its stream, or a config file that can't be read (that stops them all). Or its folder is missing, or none of its providers is set up and enabled. `status` says which, and so does running it by hand. Fix that, and the next run goes ahead; an app that didn't open is tried again within five minutes, or at once with `autono apps open <name>` |
| *routine* failed | Read the run (`runs show <id>`, or click the reason). Fix it, then run it again |
| *routine* was skipped | Over the usage limit ([[Guides/Settings#Usage limit\|Usage limit]]) |
| *routine* missed its run | The computer was asleep or off past the routine's `staleness`, or other runs took too long. Run it by hand if it still matters (`run <name>`); one whose runs stand alone has it as a gap to catch up (`automations catch-up <name>`) |
| *routine* didn't start at *time* | Its time passed without a run: the daemon may be stuck. Check the daemon log |
| *routine* is stuck | Its run is going past its timeout. `autono stop <name>` |
| *something* is stuck: it began to … and hasn't finished | A part of the app is taking far longer than it should. If it was reading a secret, check that the keyring is unlocked. Otherwise restart the daemon: `autono login-items stop`, then `autono login-items start` |
| *hook* can't run | A hook that's on, whose stream is missing, not trusted, failing (its polls fail, or, live, it keeps ending) or can't open an app it needs, or which isn't trusted. `autono automations show <name>` and `autono streams show <stream>` say which; a stream that isn't trusted is trusted with the hook (`autono automations trust <name>`, or **Turn On…** on its screen) ([[Guides/Writing a hook\|Writing a hook]]) |
| *hook* was paused: it was due to run … | It ran far past its rate: its action may set it off again. Fix that, then `autono automations resume <name>` (it says *was skipped* until its next run); `autono automations pause <name>` keeps it off and calm |

A routine whose own run failed stays red until its next run goes well (or you pause it). One that's red because of something it needs is well again as soon as that is.

## Run history
`autono runs` lists recent runs with their outcome and reason; `autono runs show <id>` shows one in full: its inputs, every tool call with what it returned, what it wrote (and any write errors), tokens and its final reply. In the menu bar app, a routine's **Runs** tab shows the same. Dry runs aren't recorded: run them in a terminal (`run <name> --dry-run`) to see what they do.

## Logs
| | |
|---|---|
| Daemon (macOS) | `~/Library/Logs/autonomator/daemon.log` |
| Daemon (Linux) | `journalctl --user -u autono-daemon` |
| Daemon (Windows) | `daemon.log` in the data folder (`%APPDATA%\autonomator\`) |
| Tray and its window (Linux, Windows) | `frontend.log` in the data folder (started again past 1 MB; the one before is `frontend.log.old`): why a window didn't open, why the daemon didn't start |
| Runs started in the background (`start`, **Run Now** in the menu bar app, a catch-up) | The daemon's log |
| Updates (installed automatically, or from Updates) | `update.log` in the data folder |
| Changes made by Claude through the MCP server | `mcp-changes.jsonl` in the data folder |

`autono paths` shows the data folder (and `frontend log`).

## Reporting a bug
When a routine or hook misbehaves and it looks like the app's fault, **Report a Bug…** on its screen (or `autono automations report <name> --include-logs`, `autono automations report <name> --include-logs`) opens a filled-in issue on GitHub. Read it, add what you expected, drag the logs zip (shown in the file manager) onto it, and submit it from your GitHub account. The issue and its logs are public: secrets that look like tokens and keys are redacted, but the runs' text and tool results aren't, so read the zip first and remove what you don't want public.

To send the logs another way, **Export Logs…** (or `autono automations logs <name>`) saves the same zip.

## Common problems
- **A server's tool is missing from `automations check`**: the server doesn't offer it, often for lack of a scope or permission on your account. Check the server's scopes, sign in again, and look at `autono mcp tools <server>`
- **"Claude Code isn't installed"**: the `claude-code` provider can't find `claude`. Install Claude Code and sign in to it; the app looks it up on your login shell's `PATH`
- **Claude Code isn't logged in during scheduled runs**: store a token with `claude setup-token` and `autono auth login claude-code`
- **The model reloads between a run's turns** (Ollama): a tool call took longer than its provider's `keep-alive` (1 minute), so Ollama freed the model: raise it (`settings set providers.ollama.keep-alive 5m`), or empty it to keep Ollama's own 5 minutes
- **"no model to run it on"** (a server other than Anthropic's): neither the routine's list nor the provider names a model: set the provider's, its name on your server: `autono settings set providers.ollama.model qwen3:8b` (`ollama list` shows the ones you've pulled)
- **"it runs on …, but"** (a server other than Anthropic's): `nothing answers at …` means the server isn't running at the provider's `url` (for Ollama, start it); `doesn't have the model` means it has no model by that name, nor an alias or a family of it (for Ollama, `ollama pull <model>`; else name another in the routine's `llmProviders`); `needs an API key` means `autono auth login <provider>`. A run that fails with "ended without reporting an outcome", or keeps calling tools wrong, is usually a model too small to call tools reliably: try a bigger one
- **"Codex isn't installed"** or **"Codex isn't signed in"**: the `codex` provider can't find `codex` on your login shell's `PATH`, or `codex login status` says it isn't signed in. Install the Codex CLI and run `autono auth login codex`. Runs read the sign-in from `~/.codex/auth.json`: one Codex keeps in the system keyring (`cli_auth_credentials_store`) isn't seen
- **"Codex's usage limit is reached"**: the run hit your Codex plan's limit; it says when to try again. The app can't see Codex's usage ahead of time, so scheduled runs still start
- **A secret "can't be read"** (`auth status` shows a problem, or a backend or routine says so): the Keychain (macOS) or keyring (Linux) holding it is locked. On macOS, unlock the login Keychain in Keychain Access. On Linux it says **"the keyring is locked"**: your secrets are in the Secret Service keyring, which is locked. A desktop session unlocks it when you log in; on a machine without one, unlock it yourself (for GNOME Keyring, `gnome-keyring-daemon --unlock`), then try again. Other `secret-tool` errors (no keyring running) are fixed the same way
- **Routines' notifications don't pop up** (Linux): the app's frontends show them, so a machine without a desktop session shows none; they're still in `autono notifications list`, and on a remote's desktops ([[Guides/Remotes#Notifications from a remote|Notifications from a remote]])
- **A remote "can't be reached"**: run `ssh <destination>` yourself: a password prompt, a host key question or a failure there is why (the daemon's `ssh` can't answer questions). A key with a passphrase needs an SSH agent the daemon can reach: when `ssh` refuses the daemon for want of one, the remote's fix says so. Give the daemon `SSH_AUTH_SOCK` where it starts (under systemd, `systemctl --user import-environment SSH_AUTH_SOCK`), then `autono login-items stop` and `autono login-items start`. Then `autono remotes check <name>`. **Incompatible** means the two versions speak different protocols: update both ([[Guides/Remotes|Remotes]])
- **`status --check` and setup say an earlier version's files couldn't be converted**: after an update, moving what the earlier version left (a folder, a setting, a secret) failed, and the message says which and why (a file it can't write, a locked keyring). Fix that, then run any `autono` command: each one tries once more, and the daemon on its next start
- **A local server isn't found by the daemon**: give its command as an absolute path, or make sure it's on your login shell's `PATH`
- **Windows: the app won't run, or Windows says it's blocked**: Smart App Control blocks unsigned programs, and the Windows version is unsigned. Turn it off (Windows Security › App & browser control › Smart App Control) to use it. SmartScreen asking ("Windows protected your PC") means the zip came through a browser: install with `install.ps1` instead, which downloads it itself
- **Windows: no tray icon**: it's in the taskbar's overflow (`^`) until you drag it out (or Settings › Personalization › Taskbar › Other system tray icons). Not running at all: start **Autonomator** from the Start menu, and check Task Manager › Startup apps has it on
- **Windows: "Couldn't open the window"**: the window couldn't open, usually for want of OpenGL (a graphics driver; on Windows on Arm, the GPU driver's, or Microsoft's OpenCL and OpenGL Compatibility Pack). `frontend.log` says why
- **Windows: no notifications**: check Settings › System › Notifications allows **Autonomator** and that Do not disturb is off; `frontend.log` names a toast that couldn't be shown
- **Windows: a sign-in can't be kept** ("A specified logon session does not exist"): Credential Manager isn't reachable from an SSH session; sign in from your desktop
