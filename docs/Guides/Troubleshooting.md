Back to [[Home]]. See also [[Guides/The menu bar app|The menu bar app]], [[Guides/Routines#Read what it did|Read what it did]].

## Start with `doctor`
```sh
autono doctor
```

It explains a red dot without calling the model or any tool: whether the scheduler is responding, and for each enabled routine whether it loads, is trusted, its folder exists, its servers connect (signed in) and offer its tools, and its last run went well. Each problem comes with its fix, often the command to run.

Narrower checks:
- `autono routines check [<name>]`: whether a routine would run (file, settings, servers, allowed tools), paused or not
- `autono plugins check [<name>]`: whether servers start and what tools they offer
- `autono auth status`: which servers are signed in
- `autono usage`: where you stand against the usage limit

## Why the dot is red
The menu lists each reason; click one to open the run it's about.

| Reason | What to do |
|---|---|
| Not responding | The scheduler isn't running (after **Quit**, until you open the app or log in again). Open the app, or run `autono login-items start`. `autono login-items status` shows whether it starts at login; if it keeps stopping, `autono daemon` in a terminal shows why |
| The scheduler can't work | The detail says why (on hover, or in `doctor`) |
| Finish Setup (N to do)… | Click it, or run `autono setup` ([[Guides/Getting started#Set it up\|Set it up]]) |
| *routine* can't be scheduled | Usually not trusted (after a change to what it can reach), a missing folder, a server that isn't added, or a required parameter without a value. The detail says which; `routines trust <name>` for trust |
| *routine* needs a sign-in | `autono auth login <server>` |
| *routine* or *hook* needs a permission | A plugin, program or stream it uses needs something macOS hasn't allowed the app (Input Monitoring, Notifications, …). `autono permissions request <permission>` asks macOS; if it asked before, turn it on at the System Settings address the command prints. `autono permissions list` shows what needs what. "Not checked yet" means the scheduler hasn't run yet |
| *routine* failed | Read the run (`runs show <id>`, or click the reason). Fix it, then run it again |
| *routine* was skipped | Over the usage limit ([[Guides/Settings#Usage limit\|Usage limit]]) |
| *routine* missed its run | The computer was asleep or off past the routine's `staleness`, or other runs took too long. Run it by hand if it still matters (`run <name>`); one whose runs stand alone has it as a gap to catch up (`routines catch-up <name>`) |
| *routine* didn't start at *time* | Its time passed without a run: the scheduler may be stuck. Check the scheduler log |
| *routine* is stuck | Its run is going past its timeout. `autono stop <name>` |
| *hook* can't run | A hook that's on, whose stream is missing, not trusted or failing (its polls fail, or, live, it keeps ending), or which isn't trusted. `autono hooks show <name>` and `autono streams show <stream>` say which; a stream that isn't trusted is trusted with the hook (`autono hooks trust <name>`, or **Turn On…** on its screen) ([[Guides/Writing a hook\|Writing a hook]]) |
| *hook* was skipped | It was paused for running far past its rate: its action may set it off again. Fix that, then `autono hooks resume <name>` |

A routine stays red until its next run goes well (or you pause it).

## Run history
`autono runs` lists recent runs with their outcome and reason; `autono runs show <id>` shows one in full: its inputs, every tool call with what it returned, what it wrote (and any write errors), tokens and its final reply. In the menu bar app, a routine's **Runs** tab shows the same. Dry runs aren't recorded: run them in a terminal (`run <name> --dry-run`) to see what they do.

## Logs
| | |
|---|---|
| Scheduler (macOS) | `~/Library/Logs/autonomator/scheduler.log` |
| Scheduler (Linux) | `journalctl --user -u autono-scheduler` |
| Scheduler (Windows) | `scheduler.log` in the data folder (`%APPDATA%\autonomator\`) |
| Tray and its window (Linux, Windows) | `frontend.log` in the data folder (started again past 1 MB; the one before is `frontend.log.old`): why a screen opened in a terminal, why the scheduler didn't start |
| Runs started in the background (`start`, **Run Now** in the menu bar app) | `start.log` in the data folder |
| Updates (installed automatically, or from Updates) | `update.log` in the data folder |
| Changes made by Claude through the MCP server | `mcp-changes.jsonl` in the data folder |

`autono paths` shows the data folder (and `frontend log`).

## Reporting a bug
When a routine or hook misbehaves and it looks like the app's fault, **Report a Bug…** on its screen (or `autono routines report <name> --include-logs`, `autono hooks report <name> --include-logs`) opens a filled-in issue on GitHub. Read it, add what you expected, drag the logs zip (shown in the file manager) onto it, and submit it from your GitHub account. The issue and its logs are public: secrets that look like tokens and keys are redacted, but the runs' text and tool results aren't, so read the zip first and remove what you don't want public.

To send the logs another way, **Export Logs…** (or `autono routines logs <name>`) saves the same zip.

## Common problems
- **A server's tool is missing from `routines check`**: the server doesn't offer it, often for lack of a scope or permission on your account. Check the server's scopes, sign in again, and look at `autono mcp tools <server>`
- **"Claude Code isn't installed"**: the `claude-code` backend can't find `claude`. Install Claude Code and sign in to it; the app looks it up on your login shell's `PATH`
- **Claude Code isn't logged in during scheduled runs**: store a token with `claude setup-token` and `autono auth login claude-code`
- **The model reloads between a run's turns** (`api` on Ollama): a tool call took longer than `llm.api.keep-alive` (1 minute), so Ollama freed the model: raise it (`settings set llm.api.keep-alive 5m`), or empty it to keep Ollama's own 5 minutes
- **"no model to run it on"** or **"set llm.api.model"** (`api` on a server other than Anthropic's): set the model routines run on, its name on your server: `autono settings set llm.api.model qwen3:8b` (`ollama list` shows the ones you've pulled)
- **"it runs on …, but"** (`api` on a server other than Anthropic's): `nothing answers at …` means the server isn't running at `llm.api.url` (for Ollama, start it); `doesn't have the model` means it has no model by that name (for Ollama, `ollama pull <model>`); `needs an API key` means `autono auth login api`. A run that fails with "ended without reporting an outcome", or keeps calling tools wrong, is usually a model too small to call tools reliably: try a bigger one
- **"Codex isn't installed"** or **"Codex isn't signed in"**: the `codex` backend can't find `codex` on your login shell's `PATH`, or `codex login status` says it isn't signed in. Install the Codex CLI and run `codex login`. Runs read the sign-in from `~/.codex/auth.json`: one Codex keeps in the system keyring (`cli_auth_credentials_store`) isn't seen
- **"Codex's usage limit is reached"**: the run hit your Codex plan's limit; it says when to try again. The app can't see Codex's usage ahead of time, so scheduled runs still start
- **A secret "can't be read"** (`auth status` shows a problem, or a backend or routine says so): the Keychain (macOS) or keyring (Linux) holding it is locked. On macOS, unlock the login Keychain in Keychain Access. On Linux it says **"the keyring is locked"**: your secrets are in the Secret Service keyring, which is locked. A desktop session unlocks it when you log in; on a machine without one, unlock it yourself (for GNOME Keyring, `gnome-keyring-daemon --unlock`), then try again. Other `secret-tool` errors (no keyring running) are fixed the same way
- **`notify_me` fails: "no desktop notification service is running"** (Linux): routines' notifications need a desktop session's notification service; on a machine without a desktop, leave `notify` out of the routine
- **A remote "can't be reached"**: run `ssh <destination>` yourself: a password prompt, a host key question or a failure there is why (the scheduler's `ssh` can't answer questions). A key with a passphrase needs an SSH agent the scheduler can reach, which `autono remotes check` says when it can't. Then `autono remotes check <name>`. **Incompatible** means the two versions speak different protocols: update both ([[Guides/Remotes|Remotes]])
- **A local server isn't found by the scheduler**: give its command as an absolute path, or make sure it's on your login shell's `PATH`
- **Windows: the app won't run, or Windows says it's blocked**: Smart App Control blocks unsigned programs, and the Windows version is unsigned. Turn it off (Windows Security › App & browser control › Smart App Control) to use it. SmartScreen asking ("Windows protected your PC") means the zip came through a browser: install with `install.ps1` instead, which downloads it itself
- **Windows: no tray icon**: it's in the taskbar's overflow (`^`) until you drag it out (or Settings › Personalization › Taskbar › Other system tray icons). Not running at all: start **Autonomator** from the Start menu, and check Task Manager › Startup apps has it on
- **Windows: screens open as text in a terminal**: the window couldn't open, usually for want of OpenGL (a graphics driver; on Windows on Arm, the GPU driver's, or Microsoft's OpenCL and OpenGL Compatibility Pack). `frontend.log` says why
- **Windows: no notifications**: check Settings › System › Notifications allows **Autonomator** and that Do not disturb is off; `frontend.log` names a toast that couldn't be shown
- **Going back to a version from before streams** (which called them watchers): it finds none, and says nothing about it. Quit the app, then in the data folder:
  ```sh
  mv streams watchers
  mv stream-data watcher-data
  mv stream-state.json watcher-state.json
  sed -i.bak 's/^\([[:space:]]*\)streams\./\1watchers./' config.yaml
  ```
  Streams and hooks from before the update work as they did, still trusted and where they left off (trust and stream state are kept under both names). One added since has a `stream.yaml` with `mode: live`, or a hook with `on: {stream: …}`, which the older version doesn't read: rename the file `watcher.yaml`, write `mode: stream` and `on: {watcher: …}`, and trust them again. Updating again moves everything back by itself
- **Windows: a sign-in can't be kept** ("A specified logon session does not exist"): Credential Manager isn't reachable from an SSH session; sign in from your desktop
