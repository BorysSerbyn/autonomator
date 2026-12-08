Back to [[Home]]. Details live in the [[Spec/Requirements/Functional/Functional Requirements|requirements]] and the [[Spec/Technical Decisions|decisions]].

## What it is
- **Autonomous processes, with little input**: what it automates runs by itself, on a schedule or when something happens, and asks little of me; it has no chat window of its own. It doesn't shut out collaboration: a routine can draft what it made and queue it for my approval (a notification waiting for me)
- **A blank canvas for routines on a schedule, and hooks on events**: a routine is an LLM prompt (one Dotprompt file on my device saying what the model should do, which tools it may use and when it runs) or a program; a hook is a prompt or a program run when something happens instead, a time or anything else. The app ships with no routines, hooks, templates or bundled integrations
- **Programs, the other kind of routine**: an executable plus a description file (its schedule, whether it writes, its secrets). They share scheduling, run, stop, pause, history and trust with LLM routines and show up in the same lists; "routine" means either kind, neither the default
- **Hooks, run on events**: a hook is a prompt or a program with a trigger instead of a schedule: it acts on the events of a watcher, a program the app runs that prints them, polled or streaming (a meeting starting, a new email). Several hooks can listen to one watcher. Hooks share running, stop, pause, history, notifications and trust with routines, but have their own folder and commands, and never show among routines; there's no "run now" for a hook, which fires with a sample event instead
- **Tools come from MCP servers**: any server I add (remote or local, or a folder I wrote), plus `notify` (`notify_me`), a plugin compiled into the app; a plugin that signs in can be added again as a second account
- **Three model backends**: Claude Code on my Claude plan (`claude-code`), a model API with my key (`api`: Anthropic's, or any OpenAI-compatible one, hosted or my own, experimental and untested), or OpenAI's Codex CLI on my Codex sign-in (`codex`, experimental and untested)
- **Catch-up**: each routine and hook says whether a run supersedes the previous ones or stands on its own; for one whose runs stand alone, every occurrence in a window without a successful run is a gap, turning it yellow, which I catch up (its oldest 20, one at a time in the background) or dismiss, and a routine can be backfilled with times it never had
- **A scheduler** that starts at login, catches up after sleep within each routine's staleness, and records every due run; the same daemon runs the watchers and the hooks
- **Permissions, known before the first run**: what runs code (a plugin, a program, a watcher) declares what the OS must allow it (input monitoring, notifications, …); a prompt needs its plugins'. The scheduler checks them as the app, and one that isn't granted is a problem before anything runs
- **Guardrails**: a tool allowlist per routine, dry runs that intercept every write, and trust: a routine runs for real only while what it can reach is what I approved; a program, a watcher or a hook's program runs only while its executable is the one I approved, and a hook only while what it acts on is too. Event data reaches a hook's prompt marked as outside data
- **Frontends over one core**: the `autono` CLI (the API), autonomator-ui on macOS, a tray on Linux and on Windows, and Claude or any MCP client through `autono mcp serve`
- **Servers**: `--server` installs a core on Linux with no UI that keeps running without a desktop session, signs in without a browser on the machine, and keeps secrets without a desktop keyring
- **Remotes**: my core connects over SSH to other cores (servers, or another desktop), and their routines and hooks show in the same pages as mine, each remote in a section of its own. From my desktop I see their runs and can run, stop, pause and resume them; adding and trusting stay on the remote itself. A remote's problems are mine: one that can't be reached, or runs an incompatible version, is red. Its notifications are shown by the desktops connected to it, and acknowledging one anywhere acknowledges it for all of them
- **The relay**: `autono-relay`, an app of its own, connects to my cores over SSH, read-only, and shows each one's status, routines, hooks and runs in a web app on my phone, behind a sign-in; I run it as I like (examples for a container and for systemd). Each core's key limits it to `serve --read-only`
- **Around runs**: run history, memories, notifications (with a link, or waiting for me to acknowledge them), a usage limit per backend, `doctor`, templates to share routines, programs, hooks and watchers, a guided `setup`
- **Distribution**: prebuilt, verified releases for macOS and Linux (desktops and servers), and experimental ones for Windows, one-command install, update and uninstall, automatic updates, a private Homebrew tap, and installing through an LLM (`AGENTS.md`)

## What it isn't
- Not a chat assistant or an open-ended agent: routines are fixed prompts run unattended, with no one answering questions mid-run
- Not tied to any service: the engine knows no specific service; integrations are MCP servers I add
- On Linux, no days-and-time picker for a routine's schedule: it's edited as its cron setting
- On Windows, experimental: unsigned (where Smart App Control is on, it blocks it) and amd64 only (Windows on Arm runs it emulated)
- Memories are mine: routines never write them
- No gaps for runs that supersede: their health stays their last run's
- Not a way to manage another machine: adding, trusting, editing or deleting a remote's routines, programs, hooks, watchers or plugins is done on the remote, in its own terminal
- No remotes of remotes: a core shows its own routines to whoever connects, never its remotes'
- Servers and relays are Linux only
- The relay only reads: no running, stopping or acknowledging from it, and no Windows core on it (it can't be a remote)
- Not a network: how my machines reach each other (a tailnet, a VPN, port forwarding), their SSH keys, and HTTPS in front of the relay are mine to set up. The app does what's within its reach: nothing listens beyond the machine, host keys are never accepted silently, and a remote's key can be limited to what it needs

## Not in scope
- **The scheduler as one more source**: the scheduler's occurrences handed to the dispatcher that runs hooks, so a schedule is one more trigger under the hood; for now the scheduler keeps its own queue
- **Watchers from plugins**: events from a plugin (an MCP server's resource subscriptions, say), beside watchers that are programs
- **Programs compiled into a build**: programs a plugin registers as Go functions, beside the executables I add
- **A program's result starting an LLM routine**: a program handing what it found to a routine to act on
- **Install links**: one-click links that pre-fill installing a template or a plugin, still reviewed and approved by me
- **A Windows core as a remote**: its routines and hooks shown on another desktop (a Windows desktop can add remotes)
- **More from the relay**: notifications on my phone (Web Push), acting from it (run, stop, acknowledge), and more users who each see some cores
- **Code-side output validation**: code checking a routine's actions against rules declared in its file; output is left to the model's judgement, corrected with memories
