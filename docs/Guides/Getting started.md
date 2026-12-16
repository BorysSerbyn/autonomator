Back to [[Home]]. Next: [[Guides/Routines|Routines]], [[Guides/The menu bar app|The menu bar app]].

## What it is
Autonomator runs **routines**: prompt files that a model (Claude) runs on a schedule in the background, with the tools you allow. Out of the box it does nothing; the routines you add give it a purpose (e.g. a morning digest of your open issues, a weekly report, a stand-up draft).

- **Routines** are prompt files (or programs) in a routines folder on your machine; **hooks**, run when something happens, are kept the same way in a hooks folder. You write them ([[Guides/Writing a routine|Writing a routine]]), install them from templates your team shares, or ask Claude to write them
- **Plugins** are MCP servers that give routines their tools: any server you add ([[Guides/Adding a plugin|Adding a plugin]]), plus `notify` (desktop notifications), which ships with the app ([[Guides/Plugins and sign-ins|Plugins and sign-ins]])
- **The model backend** runs routines: `claude-code` (Claude Code on your Claude plan), `api` (a model API with your key: Anthropic's, paid per token, or any OpenAI-compatible one, hosted or your own such as Ollama; experimental, untested) or `codex` (OpenAI's Codex CLI on your Codex sign-in; experimental, untested)
- **The scheduler** starts at login and runs enabled routines on their schedules
- **The `autono` CLI** does everything; every command has `--help`
- **The menu bar app** (macOS) shows whether all is well and lets you manage routines without a terminal; on Linux and Windows, **the tray** shows the same status, menu and notifications ([[Guides/The menu bar app|The menu bar app]])
- **The MCP server** gives Claude everything the CLI does ([[Guides/Using it from Claude|Using it from Claude]])

## Requirements
- macOS 14 or later on a Mac with Apple silicon (Intel Macs aren't supported), Linux (x86-64 or ARM64), or, experimental, Windows 10 (1809 or later) or 11 (x64; on Windows on Arm it runs emulated)
- What your model backend needs: once installed, the installer asks which one routines run on (`claude-code`, `api`, `codex`, or `none` for a machine that only runs programs, program hooks and streams), as setup does, and says what it still needs, such as [Claude Code](https://claude.com/claude-code) or the Codex CLI at a version the app works with. With `--yes` or no terminal, or on an update, it asks nothing: setup chooses later
- Linux only: `secret-tool` (package `libsecret-tools`) to keep sign-ins, and a systemd user session to start the scheduler at login. The tray needs a desktop with a system tray (StatusNotifierItem): on GNOME, the AppIndicator extension, which Ubuntu enables by default

## Install
From a checkout of the repository:

```sh
./install.sh
```

Or without a checkout:

```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash
```

Neither needs a GitHub account or the GitHub CLI. (An app built on Autonomator whose releases are private is different: installing and updating it need a GitHub sign-in that can read them, with `gh auth login` or a token in `GH_TOKEN`.)

It downloads the latest release for your machine, checks its checksum (and on macOS its signature), installs it, links `autono` into `~/.local/bin`, starts the scheduler, and the menu bar app on macOS or the tray in a Linux desktop session, now and at login, then offers to run setup. If `~/.local/bin` isn't on your `PATH`, add it.

| | Where the app goes |
|---|---|
| macOS | `~/Applications/Autonomator.app` |
| Linux | `~/.local/lib/autonomator` |
| Windows | `%LOCALAPPDATA%\Programs\autonomator` |

`./install.sh --help` lists its options (`--version`, `--from <archive>`, `--yes`, `--files-only`, `--server`). `--server` installs a server, with no UI, on Linux: [[Guides/Installing a server|Installing a server]].

### On Windows (experimental)
In PowerShell (no administrator needed):

```powershell
irm https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.ps1 | iex
```

With options (`--yes`, `--version`, `--from <zip>`, as `install.sh` takes them): `& ([scriptblock]::Create((irm https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.ps1))) --yes`.

It checks Claude Code, downloads the latest release and checks its checksum, installs it for you alone, adds `autono` to your `PATH` (a new terminal sees it), puts **Autonomator** in the Start menu, starts the scheduler and the tray now and at login, then offers to run setup.

The Windows version is experimental:
- **Unsigned**: releases are checked by checksum, not signed. Installing with `install.ps1` keeps SmartScreen from asking. **Smart App Control**, where it's on (some new Windows 11 installs: Windows Security › App & browser control), blocks unsigned programs, so the app won't run; turning it off is the way (Windows doesn't let you turn it back on without resetting)
- **The tray's icon** goes to the taskbar's overflow (`^`) at first: drag it out, or turn it on in Settings › Personalization › Taskbar › Other system tray icons
- **The window** (Setup, Settings, Routines…) needs OpenGL, which a PC's graphics driver has; where it can't open, the tray says why in an alert, and `autono` still works in a terminal
- **Sign-ins** are kept in Credential Manager, which an SSH session can't reach: sign in from your desktop

### Building it from the checkout
When there's no published release for your machine, `install.sh` says so. Build it instead:

- **macOS**:
  1. Install the Xcode command line tools (`xcode-select --install`) and Homebrew, then `make deps` (Go and the other build tools)
  2. Create a code-signing certificate once, so macOS keeps its permission grants across rebuilds: Keychain Access › Certificate Assistant › Create a Certificate…, named `Autonomator Dev`, Identity Type **Self-Signed Root**, Certificate Type **Code Signing**. `security find-identity -v -p codesigning` should list it
  3. `make install`: builds, installs and starts the app as above. `autono update` then builds newer release tags from this checkout
- **Linux**: `make deps` (Go and the build tools, through dnf or apt), then `make install`: builds this machine's package and installs it as `install.sh` would. Its window is built in Docker; without Docker, `make install LINUX_WINDOWS=native` builds it with the libraries `make deps` installed. `autono update` then builds newer release tags from this checkout, with Docker running

### Homebrew
If you've been given access to the private Homebrew tap: `brew install --cask autonomator` on macOS, `brew install autonomator` on Linux, with `HOMEBREW_GITHUB_API_TOKEN` set to a token that can read the repository. An app installed with Homebrew is removed with `brew`; on Linux it's also updated with `brew upgrade`.

### Through an AI agent
Tell Claude Code (or another coding agent) to "find the autonomator repo and install it". It follows `AGENTS.md` in the repository: it installs the app, then walks you through setup, asking you for each choice instead of choosing for you.

## Set it up
Setup takes you through what the app needs, in order:

1. **Templates** (optional): if any templates are made for particular projects, which projects you work on; then which templates to install. None are picked by default, and with no templates available the step has nothing to offer
2. **Model backend**: `claude-code`, `api` or `codex`, and its sign-in; on `api`, the model API's URL and, on a server other than Anthropic's, which of its models to run ([[Guides/Plugins and sign-ins#Model backend|Model backend]])
3. **Plan usage** (only if the app can't read your Claude plan's usage from Claude Code): reading it from your Claude Code status line instead ([[Guides/Settings#Usage limit|Usage limit]])
4. **Claude Code** (on the `claude-code` backend): setup connects Claude Code to the app's MCP server, without asking, so `/mcp` lists it in every folder ([[Guides/Using it from Claude|Using it from Claude]])
5. **Automations to fix**: any routine or hook that can't run, and why (and, under **Data**, if after an update an earlier version's files couldn't be converted, what failed)
6. **Apps to keep running**, **Permissions** and **Sign-ins**: each app they need (open or install it, or **Review and Trust…**, which shows its scripts and their checksums before you trust it), each permission the OS must allow, and each server your routines and hooks sign in to. One that needs something set up first walks you through it before asking for anything ([[Guides/Plugins and sign-ins|Plugins and sign-ins]])
7. **Turn on automations**: what each routine or hook can reach, for you to approve; one yes trusts it and runs it on its schedule, or a hook on its events ([[Guides/Routines#Turn it on|Turn it on]])

Run it in a terminal with `autono setup`, which asks before each step and skips what's done, or open **Finish Setup (N to do)…** from the menu bar or the tray (also **Setup** in the app's window), which shows every step with a button for each. Run it again any time, e.g. after adding a routine. Until the required steps are done, the menu bar dot is red with "Setup isn't finished".

## Update
New releases install by themselves, as soon as no routine or hook is running, and a notification tells you; **Manage Updates…** in the menu bar app's or tray's menu turns that off, shows what's new, and checks and installs now (see [[Guides/The menu bar app#Updates|Updates]]). In a terminal, `autono update` installs the latest release if it's newer (`--check` only reports; `update progress` says what one installing is doing; `update status` where updates stand). It verifies the download like the installer, replaces the app where it is and restarts it. Your routines, settings and sign-ins are kept.

## Uninstall
`autono uninstall` removes the app, its `autono` link and its login items. Your config, routines, history, logs and secrets stay, unless you add `--purge`.

## Where things are
`autono paths` shows where the app keeps its config file, routines and hooks folders, history, saved state (runs, trust, notifications) and templates. The data folder is `~/Library/Application Support/autonomator/` on macOS, `~/.config/autonomator/` on Linux and `%APPDATA%\autonomator\` on Windows; on macOS the scheduler logs to `~/Library/Logs/autonomator/scheduler.log`, on Windows to `scheduler.log` in the data folder.

## On Linux
The CLI and the scheduler work as on macOS. Only templates that run on Linux are offered. The scheduler is the systemd user unit `autono-scheduler.service` (logs: `journalctl --user -u autono-scheduler`). systemd runs it only while you're logged in: on a server, to run routines when you're not, turn on lingering once (`sudo loginctl enable-linger $USER`; the installer says so when it's off). If you set `XDG_CONFIG_HOME`, set it for systemd's user session too (`~/.config/environment.d/`), or the scheduler reads another config folder than `autono` (the installer notes it).

In a desktop session the **tray** takes the menu bar app's place: the same icon and status dot, menu and notifications ([[Guides/The menu bar app#The Linux tray|The Linux tray]]). It starts at login from `~/.config/autostart/autono-tray.desktop`, and the installer starts it at once when you install from the desktop. On a machine with no desktop nothing starts it, and the app works the same without it.

On GNOME the tray shows only with the **AppIndicator extension**: Ubuntu enables it by default; elsewhere install "AppIndicator and KStatusNotifierItem Support" (package `gnome-shell-extension-appindicator`) and turn it on. KDE Plasma, Xfce, Cinnamon and most other desktops show it as they are.

## On Windows
Experimental (see [[#On Windows (experimental)|installing it]]). The CLI and the scheduler work as on macOS; only templates that run on Windows are offered. The scheduler and the **tray** start at login (Task Manager's Startup apps lists both, and turning one off there is the same as `autono login-items disable`). The tray has the menu bar app's icon, status dot, menu and notifications; a notification waiting for you has an **Acknowledge** button. Programs are `.exe`, `.cmd`, `.bat` or `.ps1` files (Windows has no execute bit). `autono uninstall` removes the app, its Start menu entry, its login items and its `PATH` entry.
