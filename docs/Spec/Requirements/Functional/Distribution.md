Back to [[Home]]. See also [[Spec/Requirements/Technical/Distribution|Technical: Distribution]], [[Guides/Getting started|Getting started]].

## Audience
- **Public**: anyone can install and update it, with no GitHub account
- **An app built on it chooses**: its releases can be public too, or private, for the people it invites, who sign in to GitHub to install and update it

## Install, update, uninstall
- **Installable without building from source**, on macOS and Linux, and on Windows (experimental: unsigned, amd64, which Windows on Arm runs emulated)
- **One command each** to install, update and uninstall, on each
- **Two kinds of install**: a desktop (no flag) and a server (`--server`, Linux only: amd64 and arm64): the CLI and the scheduler, with no tray, window or app menu entry, the scheduler a service that starts with the machine once I keep my user session running (the installer gives the command). The kind is kept through updates; installing the other kind over one replaces it. See [[Spec/Requirements/Functional/Functional Requirements#Servers|Servers]]
- **Verified**: installing and updating only ever install a release verified as the one published, and nothing from it runs before that check passes
- **Updates move only to published releases**, never to unreleased commits; a development build newer than the latest release is left alone. `update --check` only reports
- **Updates say what's wrong**: when the releases can't be read (no network; for a private app, no GitHub access), updating says why and changes nothing
- **Updates show their progress**: while one installs, what it's doing (downloading, verifying, installing, or building, which takes minutes), so it never looks stuck; and how it ended if it failed
- **Updates keep everything**: my routines, settings, sign-ins and whether the app starts at login
- **Automatic updates, on by default** (existing installs too, unless I turned them off): a newer release installs by itself, with nothing for me to do, as soon as the scheduler finds it (it checks every hour) and no routine or hook is running: nothing else holds it back. A notification says afterwards that it's updated to X, and clicking it shows what's new. Install updates automatically (Updates) or `update.auto` turns them off
- **A failed automatic update says so**, in a notification, and the version I had keeps working; the same release is tried again a day later, a newer one as soon as it's found
- **Only what can be installed safely by itself is**: published releases with a download for this machine, never pre-releases or drafts, and never development builds (they move forward with `make install`), Homebrew formula installs (brew updates those) or a build from the source checkout; those are installed by hand
- **Checked every hour** by the scheduler (a private app's with the same GitHub sign-in as `update`), so the menu and Updates know of a newer release without asking GitHub; when the releases can't be read, Updates says why and nothing installs
- **Release notes**: Updates shows the installed version's notes and a newer release's, as their GitHub releases have them (`update notes`)
- **Renamed without losing anything**: an install made under the app's former name (Process Automator, `procauto`) becomes Autonomator when it updates, or when Autonomator is installed on the same machine: my routines, settings, history, sign-ins, memories and trust are kept, and so is whether each login item starts at login; Claude Code's status line and Claude Code's and Codex's MCP server for the app point at `autono`; the former app, CLI, login items and app menu entry go. What can't be moved then (a locked keychain) is said, kept where it was, and moved by `autono migrate` later. An app built on it that renamed only some of its names (its display name alone, say) moves only what carries those: on macOS the app goes to its new name, its login items and CLI following it, and its data, secrets and MCP servers stay as they are
- **Uninstalling keeps my data**: config, routines, history, logs and secrets stay unless I ask for them to go too
- **Starts at login**: install sets the scheduler, and the menu bar app on macOS, the tray in Linux desktop sessions or the tray on Windows, to start at login and starts them now (the tray only in a desktop session: a headless machine runs without it)
- **Found where apps are**: on macOS the app is in `~/Applications`; on Linux install adds it to the desktop's app menu, on Windows to the Start menu, and uninstall removes it
- **Seamless dev updates**: reinstalling a local build is one quick command; no re-granting permissions, no re-entering secrets, no logging out; running apps restart on the new build
- **Homebrew**: a private tap, for invited people (a cask on macOS, a formula on Linux); Windows has no package manager entry

## Versions
- **Every install is a known version**, following semantic versioning (major.minor.patch)
- **Shown** in the menu bar app's or tray's menu and by the CLI (`version`, `--version`)
- **Development builds are marked** as such (`0.1.0-dev+<commit>`), distinct from releases
- **Cutting a release is one command**

## First-run setup
- **Choosing the model backend at install**: the installer asks which backend routines run on (`claude-code`, `codex`, `api`) or **none**, for a machine that only runs programs, program hooks and watchers; it asks with setup's own question (`claude-code` first), saying what the choice still needs (Claude Code or Codex installed, at a version the app works with), and records it as the `llm.backend` setting. On an update or reinstall it keeps the setting and asks and checks nothing. With no terminal to ask in (`--yes`, a pipe), it asks nothing and checks nothing: setup's backend step, or `settings set llm.backend …`, chooses later
- **Guided setup** (`setup` in a terminal, Finish Setup… in automator-ui and the Linux tray): optional templates (first asking which projects I work on, when any templates are made for a project), the model backend and its sign-in (on `api`, the model API's URL and, on a server other than Anthropic's, which of its models to run), reading my Claude plan's usage when the default way can't, connecting Claude Code to the app's MCP server (on the `claude-code` backend), routines that can't run, sign-ins for the servers my routines use, and turning each routine on: trusting it with what it can reach and running it on its schedule, in one yes
- **Asks before each step**, except connecting Claude Code to the app's MCP server, which it does without asking; skips what's done, and can run again any time
- **Unfinished setup shows**: until the required steps are done, the status dot is red with "Finish Setup (N to do)…", opening setup
- **Usable without routines**: installing templates is optional

## Installing through an LLM
- **I can tell an LLM** (e.g. Claude Code) "find the autonomator repo and install it", and it installs the app by following instructions the repository keeps for LLMs
- **It asks rather than chooses**: it guides me through the same choices as the installer and setup (which templates, the model backend, sign-ins, turning routines on), one question at a time
