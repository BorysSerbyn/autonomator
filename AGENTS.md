# Installing Autonomator (for an AI agent)

Follow this when someone asks you to install autonomator for them. (Working on the code instead? See `docs/Guides/Developing.md`.)

## What the app does
Autonomator runs **routines**: prompt files that a model (Claude, through Claude Code or Anthropic's API; or, experimental and untested, a model on their own server such as Ollama, or OpenAI's through the Codex CLI) runs in the background, on a schedule or when something happens, with tools from **plugins** (any MCP server they add) and the app's own `notify_me`. Out of the box it does nothing: anything a prompt plus tools can do, a routine can do. Around that it has:
- **routines:** create, edit, run now or as a dry run (nothing posted), pause, stop, delete; schedules in plain words; run history with every tool call, output and cost;
- **plugins:** add any MCP server (remote, local, or a folder they wrote), try it before it's installed, sign in;
- **settings:** app-wide and per routine (schedule, model, effort, timeout, working folder, which tools it may use, ...);
- **memories** routines read, desktop **notifications** routines send, **templates** to start from, an **LLM budget** that keeps scheduled runs from overspending, and **guardrails**: a routine runs for real only once trusted with what it can reach;
- a menu bar app on macOS (status, routines, settings, setup), a tray in Linux desktop sessions and on Windows (status, routines, notifications, updates, settings, setup), and `doctor` to explain anything red.

**All of it is yours through the app's MCP server and its CLI**, and it's very powerful: the server's tools are the commands for making automations (status, automations and runs, the guide, plugins and their tools; adding, changing, running and deleting), and the `autono` CLI, run in your shell, does everything else (`autono help`), so you can do basically anything the person can, such as writing and testing new routines, adding plugins, reading run history, changing settings and running routines. On the `claude-code` backend, the app connects Claude Code to it by itself; for another MCP client, its stdio command is `autono mcp serve`. How to write a routine and how to add a plugin is in the app: `autono guide automations` and `autono guide plugins` (the `guide` tool over MCP); read them before doing either.

Tools that change things are marked so the client asks first, and sign-ins happen in the person's browser, never through you. A few things you do only when the person asks: trusting a routine to run for real, installing a page (its yes trusts what comes with it), adding a stream or an app, and giving a run `--extra`. Uninstalling the app and the daemon itself stay with them.

## Installing it
Your job is to run the commands and to ask the person, never to choose for them. Everything below runs without an interactive terminal: read `--json` output, and pass `--yes` only after they've answered. Ask one question at a time, in plain words, quoting what the app says (each setup problem's `text` and `fix`).

## 1. Check the prerequisites
- **OS**: macOS 14 or later on Apple silicon (not Intel Macs), Linux (x86-64 or ARM64), or Windows (x86-64, experimental: see below). Nothing else is supported; stop and say so.
- **curl**: installing downloads the release with it. No GitHub account or GitHub CLI is needed: the releases are public.
- **Linux only**: `secret-tool` (package `libsecret-tools`) for keeping sign-ins, and a systemd user session for starting the daemon at login. Install the package only if they agree.
- **Already installed?** If `autono version --json` works, the app is there: offer `autono update` instead, and go on to step 3.

Don't install a provider's tools or the apps behind MCP servers (Claude Code, the Codex CLI, local servers) yourself; setup says when one is needed, and you ask.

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

It downloads the latest release for this machine, checks its checksum (and on macOS its signature), installs it (macOS: `~/Applications/Autonomator.app`; Linux: `~/.local/lib/autonomator`), links `autono` into `~/.local/bin`, and starts the daemon (and the menu bar app on macOS, or the tray in a Linux desktop session) now and at login. On a Linux machine without a desktop it says the tray starts only in desktop sessions: that's expected, nothing is missing. If a check fails, show them the error; don't work around it.

**No published release for this machine** (install.sh says so): build it from a checkout instead (clone `https://github.com/BorysSerbyn/autonomator` first if there isn't one). On macOS:
1. Prerequisites, each with their go-ahead: the Xcode command line tools (`xcode-select --install`: *they* confirm the dialog), Homebrew, then `make deps` (Go and the other build tools).
2. A code-signing identity named `Autonomator Dev`, which keeps macOS permission grants across rebuilds. *They* create it in Keychain Access, following `docs/Guides/Getting started.md` → "Building it from the checkout"; check with `security find-identity -v -p codesigning`.
3. `make install`. It builds the core and the app, installs them as above, and remembers this checkout: `autono update` builds newer tagged releases from it until releases are published.

On Linux: ask *them* to run `make deps` in their own terminal (it installs Go and the build tools through dnf or apt, with sudo, which asks for their password), then `make install LINUX_WINDOWS=native` (without Docker or Podman the app's window is built with this machine's libraries, which `make deps` installed; with either running, leave out `LINUX_WINDOWS=native`). It remembers this checkout too, but `autono update` builds from it only with Docker or Podman running.

If `~/.local/bin` isn't on their PATH, use `~/.local/bin/autono` below and tell them how to add it.

## 3. Walk them through setup
On a first install with a terminal, the installer asked for a provider to run prompts on and offered the templates. Without one (`--yes`, or you), do both with them now:
- **Templates** (optional): run `autono templates list --json` (there may be none: then offer to write their first routine with them instead, or skip). A template's `llmProviders`, when it has any, are the only providers it runs on until they list others: tell them when none of those is set up.
  1. **Projects**, if any template has a `project`: ask, on its own, which of those projects they work on, naming every one, even when there's only one, plus "none of these". Show no templates yet, and don't assume the answer.
  2. **Templates**: list each template as its own choice, with its id, description and parameters: those of their projects, then those with no project. Never bundle templates into one choice, but a hook is one with the stream it listens to: a stream in its `with` is installed with it (its params are among the routine's), and isn't listed on its own; an app in its `with` is installed with it too, and is also listed on its own. Templates with the same name install as the same routine, so they're alternatives: offer the one of their project. **None are picked by default**: install only the ones they name, asking for each parameter's value (or keeping its default if they say so): `autono templates install <tags>/<name> [--set <param>=<value>]...`.
- **Providers**: ask which provider their prompts should run on, listing the four choices, one short line each, and recommending Claude Code. There can be several, one enough to start with; each prompt runs on the first on its own list (`llmProviders`) that's set up and enabled:
  1. `claude-code`: Claude Code on their Claude subscription (recommended): `autono providers add claude-code`
  2. a model API with their key: Anthropic's, paid per token, or any OpenAI-compatible server, hosted (OpenAI, DeepSeek…) or their own (Ollama…)
  3. `codex`: OpenAI's Codex CLI (experimental, untested): `autono providers add codex`. If Codex isn't installed or signed in, ask them to install it and run `codex login` themselves (it signs in in their browser)
  4. none, for a machine that only runs programs and streams: `autono settings set llm.needs-provider false`. Prompts can't be added or run there; enabling a provider later turns them on

  For **a model API**, ask which: Anthropic's (`https://api.anthropic.com`), or another URL, which speaks the OpenAI-compatible protocol. Each is a provider of its own, with a name (`anthropic`, `ollama`…): `autono providers add <name> <url> [--model <model>]`. `autono providers list` shows those already there; adding one never changes another. Its key is entered by *them*: `autono auth login <name> --browser`. On another server than Anthropic's, tell them it's experimental and untested, and that small models often call tools badly: a server of their own needs a model pulled, which *they* do themselves (for Ollama, at `http://localhost:11434/v1`: install it, then `ollama pull <model>`, e.g. `qwen3:8b`); don't install Ollama or pull models yourself. Ask for the model's name on it (`ollama list` shows the ones pulled) and give it as `--model`, or later with `autono settings set providers.<name>.model <model>`: a prompt runs on that model when its list gives none for the provider. For Apple Intelligence, on a Mac with Apple silicon and macOS 26 or later, ask them to run `autono setup --provider` in a terminal: it offers to install apfel, the third-party server it runs through, adds it as an app that is kept open, and adds the provider that uses it.

  A template or prompt that doesn't list the provider they chose can't run on it until it's added: `autono settings set automations.<name>.llmProviders "<provider> [model=<model>] [effort=<effort>], ..."` replaces the whole list, and `autono settings reset automations.<name>.llmProviders` brings back the author's.

While Claude Code or Codex is an enabled provider, the app connects it to its MCP server by itself (unless they turn `mcp.connect` off): tell them a session that's already running (yours too) needs a restart to see it.

Then:
```sh
autono setup --json
```

lists the setup problems, what only they can set up: each with its `text` (what's wrong), its `fix` (how), and `actions`, the commands in the fix. It changes nothing. For each one, in order:

1. Tell them its `text` and `fix`, and ask before doing anything.
2. With their go-ahead, take its actions:
   - one with a `setting` sets that setting: ask its value, then `autono settings set <setting> <value>`;
   - one with `review` trusts something: run its command with `--check --json` instead of `--yes` first, show them what it can reach (its servers, its tools split into writes and reads, an app's scripts and checksums), and run it with `--yes` only if they agree. For a routine or hook, `autono automations trust <name> --yes --resume` trusts it and runs it on its schedule or events together;
   - `sign-in` (`autono auth login <server> --browser`) opens their browser to sign in (or to a local page for a key, which shows first anything to do beforehand). They do it there; secrets never pass through you. Wait for the command to finish;
   - `allow` (`autono permissions request <permission>`) has the OS ask them (macOS shows its prompt once; after that, its `fix` says where in System Settings *they* turn it on);
   - any other, run it as it is.
3. Run `autono setup --json` again: answers can add problems (adding a provider can need a sign-in).

Setup is finished when `autono setup --json` lists no problems. Problems they skip stay listed, and `autono setup` can be run again any time.

## 4. Finish
Tell them:
- what's installed and running (`autono automations list`, and the hourglass in the macOS menu bar or the Linux tray; on GNOME the tray needs the AppIndicator extension, which Ubuntu enables by default);
- `autono doctor` explains a red light; new releases install by themselves at a quiet moment (`update.auto`; **Manage Updates…** in the menu turns that off, checks and installs now), and `autono update` installs one at once; `autono uninstall` removes the app (`--purge` also removes their config, routines, history, logs and secrets);
- you (or any MCP client) can do basically anything with the app from now on through its MCP server (with Claude Code as a provider, the app connected it; after a restart `/mcp` lists `autono`): offer to help them write their first routine (`autono guide automations` says how).
