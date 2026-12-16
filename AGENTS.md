# Installing Autonomator (for an AI agent)

Follow this when someone asks you to install autonomator for them. (Working on the code instead? See `docs/Guides/Developing.md`.)

## What the app does
Autonomator runs **routines**: prompt files that a model (Claude, through Claude Code or Anthropic's API; or, experimental and untested, a model on their own server such as Ollama, or OpenAI's through the Codex CLI) runs in the background, on a schedule or when something happens, with tools from **plugins** (MCP servers: `notify`, which ships with the app, plus any MCP server they add). Out of the box it does nothing: anything a prompt plus tools can do, a routine can do. Around that it has:
- **routines:** create, edit, run now or as a dry run (nothing posted), pause, stop, delete; schedules in plain words; run history with every tool call, output and cost;
- **plugins:** add any MCP server (remote, local, or a folder they wrote), try it before it's installed, sign in;
- **settings:** app-wide and per routine (schedule, model, effort, timeout, working folder, which tools it may use, ...);
- **memories** routines read, desktop **notifications** routines send, **templates** to start from, an **LLM budget** that keeps scheduled runs from overspending, and **guardrails**: a routine runs for real only once trusted with what it can reach;
- a menu bar app on macOS (status, routines, settings, setup), a tray in Linux desktop sessions and on Windows (status, routines, notifications, updates, settings, setup), and `doctor` to explain anything red.

**All of it is yours through the app's MCP server**, and it's very powerful: every CLI command is a tool, so through it you can do basically anything the person can, such as writing and testing new routines, adding plugins, reading run history, changing settings and running routines. On the `claude-code` backend, setup connects Claude Code to it (the `mcp` step below); for another MCP client, its stdio command is `autono mcp serve`. How to write a routine and how to add a plugin is in the app: `autono guide automations` and `autono guide plugins` (the `guide` tool over MCP); read them before doing either.

Tools that change things are marked so the client asks first, and sign-ins happen in the person's browser, never through you. A few things stay with the person, by design: trusting a routine to run for real, uninstalling the app, and the scheduler itself.

## Installing it
Your job is to run the commands and to ask the person, never to choose for them. Everything below runs without an interactive terminal: read `--json` output, and pass `--yes` only after they've answered. Ask one question at a time, in plain words, quoting what the app says (each setup step's `ask` and `status`).

## 1. Check the prerequisites
- **OS**: macOS 14 or later on Apple silicon (not Intel Macs), Linux (x86-64 or ARM64), or Windows (x86-64, experimental: see below). Nothing else is supported; stop and say so.
- **curl**: installing downloads the release with it. No GitHub account or GitHub CLI is needed: the releases are public.
- **Linux only**: `secret-tool` (package `libsecret-tools`) for keeping sign-ins, and a systemd user session for starting the scheduler at login. Install the package only if they agree.
- **Already installed?** If `autono version --json` works, the app is there: offer `autono update` instead, and go on to step 3.

Don't install the model backend's tools or the apps behind MCP servers (Claude Code, the Codex CLI, local servers) yourself; setup says when one is needed, and you ask.

## 2. Install
Without a checkout:

```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash -s -- --yes
```

or from a checkout of the repository, `./install.sh --yes`.

On Windows (experimental; tell them it's unsigned, and that Smart App Control, where it's on, blocks it), in PowerShell:

```powershell
& ([scriptblock]::Create((irm https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.ps1))) --yes
```

It downloads the latest release for this machine, checks its checksum (and on macOS its signature), installs it (macOS: `~/Applications/Autonomator.app`; Linux: `~/.local/lib/autonomator`), links `autono` into `~/.local/bin`, and starts the scheduler (and the menu bar app on macOS, or the tray in a Linux desktop session) now and at login. On a Linux machine without a desktop it says the tray starts only in desktop sessions: that's expected, nothing is missing. If a check fails, show them the error; don't work around it.

**No published release for this machine** (install.sh says so): build it from a checkout instead (clone `https://github.com/BorysSerbyn/autonomator` first if there isn't one). On macOS:
1. Prerequisites, each with their go-ahead: the Xcode command line tools (`xcode-select --install`: *they* confirm the dialog), Homebrew, then `make deps` (Go and the other build tools).
2. A code-signing identity named `Autonomator Dev`, which keeps macOS permission grants across rebuilds. *They* create it in Keychain Access, following `docs/Guides/Getting started.md` → "Building it from the checkout"; check with `security find-identity -v -p codesigning`.
3. `make install`. It builds the core and the app, installs them as above, and remembers this checkout: `autono update` builds newer tagged releases from it until releases are published.

On Linux: ask *them* to run `make deps` in their own terminal (it installs Go and the build tools through dnf or apt, with sudo, which asks for their password), then `make install LINUX_WINDOWS=native` (without Docker the app's window is built with this machine's libraries, which `make deps` installed; with Docker running, leave out `LINUX_WINDOWS=native`). It remembers this checkout too, but `autono update` builds from it only with Docker running.

If `~/.local/bin` isn't on their PATH, use `~/.local/bin/autono` below and tell them how to add it.

## 3. Walk them through setup
```sh
autono setup --json
```

lists every step in order (`templates`, `backend`, `usage` when needed, `mcp` on the `claude-code` backend, a `routine` to fix, then what routines need: `app`, `permission`, `sign-in`; then `turn-on`), each with `done`, `optional`, `auto`, `status`, `ask` and `commands` (and the `group` it's shown in). It changes nothing. For each step that isn't `done`, in order:

1. If it's `auto`, run its `commands` without asking and tell them what you did. Otherwise tell them its `status`, and ask its `ask`.
2. Run its `commands` with their answers in place of the `<placeholders>` (a trailing `# comment` says when a command applies).
3. Run `autono setup --json` again: answers can add steps (installing a template adds its sign-ins and its turn-on step; choosing `claude-code` adds `mcp`).

What each kind needs:
- **`templates`** (optional): run `autono templates list --json` (there may be none: then offer to write their first routine with them instead, or skip). Offer only templates with `supportsBackend`: the others need another backend, and installing them is refused.
  1. **Projects**, if any template has a `project`: ask, on its own, which of those projects they work on, naming every one, even when there's only one, plus "none of these". Show no templates yet, and don't assume the answer.
  2. **Templates**: list each template as its own choice, with its id, description and parameters: those of their projects, then those with no project. Never bundle templates into one choice, but a hook is one with the stream it listens to: a stream in its `with` is installed with it (its params are among the routine's), and isn't listed on its own; an app in its `with` is installed with it too, and is also listed on its own. Templates with the same name install as the same routine, so they're alternatives: offer the one of their project. **None are picked by default**: install only the ones they name, asking for each parameter's value (or keeping its default if they say so): `autono templates install <tags>/<name> [--set <param>=<value>]...`.
- **`backend`**: ask which backend runs routines, listing the four choices as the `ask` does, one short line each, and recommending `claude-code`:
  1. `claude-code`: Claude Code on their Claude subscription (recommended)
  2. `api`: a model API with their key: Anthropic's, paid per token, or any OpenAI-compatible server, hosted (OpenAI, DeepSeek…) or their own (Ollama…)
  3. `codex`: OpenAI's Codex CLI (experimental, untested)
  4. `none`: no model at all, for a machine that only runs programs and streams (prompt routines can't be added or run; setting a backend later turns them on)

  Then `autono settings set llm.backend <choice>`, and check again.
  - **`api`**: ask which model API: Anthropic's (the default, `llm.api.url`) or another URL, which speaks the OpenAI-compatible protocol; set it with `settings set llm.api.url <url>` when it isn't the default. On Anthropic's API, if it needs a key, `autono auth login api --browser` opens a page in their browser where *they* enter it. On another server, tell them it's experimental and untested, and that small models often call tools badly: a server of their own needs a model pulled, which *they* do themselves (for Ollama: install it, then `ollama pull <model>`, e.g. `qwen3:8b`); don't install Ollama or pull models yourself. Ask for the model's name on it (`ollama list` shows the ones pulled) and run `settings set llm.api.model <model>`: every routine runs on that model, unless its file names one with `openai/`. If `autono doctor` then says the server needs an API key (hosted ones do), `autono auth login api --browser`.
  - **`codex`**: if the step's `status` says Codex isn't installed or signed in, ask them to install it and run `codex login` themselves (it signs in in their browser), then check again.
- **`mcp`** (`auto`, only on the `claude-code` backend): run `autono mcp connect`, without asking. It registers the app's MCP server with Claude Code at user scope, so `/mcp` lists `autono` in every folder. It's required: don't skip it. Tell them a Claude Code session that's already running (yours too) needs a restart to see it.
- **`usage`** (only on the `claude-code` backend, when Claude Code's `/usage` can't be read): ask whether to read the plan's usage from their Claude Code status line instead; if yes, `autono usage statusline install` (their status line keeps showing what it shows now).
- **`routine`**: a routine that won't run; `autono doctor --json` says why and how to fix it. Explain it; fix it only with their go-ahead.
- **`app`**: an app something needs running (or reopened after a hold): its commands open it (`apps open`), install it (`templates install`), or trust its scripts: always show them `autono apps trust <app> --check --json` (its scripts and their checksums) first, then `apps trust <app> --yes` only if they agree. Ask its `ask` first.
- **`permission`**: an OS permission a routine needs: with their go-ahead, `autono permissions request <permission>` has the OS ask them (macOS shows its prompt once; after that, its `status` says where in System Settings *they* turn it on).
- **`sign-in`**: `autono auth login <server> --browser` opens their browser to sign in (or to a local page for a key). They do it there; secrets never pass through you. Wait for the command to finish.
- **`turn-on`**: one step per routine or hook: trusting it with what it can reach and running it on its schedule (a hook: when its events come). If its commands include `--check`, run that check (`autono automations trust <name> --check --json`, or `automations trust` for a hook) and show them what the routine can reach (its servers, and its tools split into writes and reads), then ask its `ask` (it gives the schedule in words). Only if they agree: its `--yes --resume` command, which trusts it and resumes it together. A trusted routine that's only paused asks just about its schedule, and that step is always optional: pausing is their choice.

Setup is finished when `autono setup --json` says `"done": true`. Steps they skip stay listed, and `autono setup` can be run again any time.

## 4. Finish
Tell them:
- what's installed and running (`autono automations list`, and the hourglass in the macOS menu bar or the Linux tray; on GNOME the tray needs the AppIndicator extension, which Ubuntu enables by default);
- `autono doctor` explains a red light; new releases install by themselves at a quiet moment (`update.auto`; **Manage Updates…** in the menu turns that off, checks and installs now), and `autono update` installs one at once; `autono uninstall` removes the app (`--purge` also removes their config, routines, history, logs and secrets);
- you (or any MCP client) can do basically anything with the app from now on through its MCP server (on `claude-code`, setup connected it to Claude Code; after a restart `/mcp` lists `autono`): offer to help them write their first routine (`autono guide automations` says how).
