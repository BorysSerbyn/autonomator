Back to [[Home]]. Details live in the [[Spec/Requirements/Functional/Functional Requirements|requirements]] and the [[Spec/Technical Decisions|decisions]].

## What it is
- **Autonomous processes, with little input**: what it automates runs by itself, on a schedule or when something happens, and asks little of me. It has no chat window. It doesn't shut out collaboration: a routine can draft something and queue it for my approval, as a notification waiting for me
- **A blank canvas**: it ships with no routines, hooks, templates or integrations
- **Automations**: each is an LLM prompt (one file saying what the model should do and which tools it may use) or a program (an executable and a description file), and neither is the default. One on a schedule is a **routine**; one on events is a **hook**. They're one list and share everything around a run
- **Streams**: programs that print events (a meeting starting, a new email), or ones built into the app (its own notifications and health, a job's pings)
- **Tools come from MCP servers I add**. The one the app gives itself is `notify_me`
- **Model backends**: Claude Code on my Claude plan, a model API with my key, or Codex on my sign-in; the last, and APIs other than Anthropic's, are experimental
- **A daemon** that starts at login and does all the work, catching up after sleep
- **Guardrails**: a tool allowlist per prompt, dry runs that hold back every write, permissions known before the first run, and trust: nothing runs for real that I haven't approved
- **Runs that replace each other, or stand alone**: for the second kind, each time without a success is a gap I catch up or dismiss
- **Frontends over one core**: the `autono` CLI, which is the API; a menu bar app on macOS; a tray and a window on Linux and Windows; and Claude, or any MCP client
- **Servers and remotes**: a core without a UI on Linux, and any core reached from mine over SSH, its automations and problems shown with my own
- **The relay**: an app of its own that shows my cores on my phone, read-only, and pushes what turns red
- **Distribution**: verified releases, one command to install, update and uninstall, automatic updates, and installing through an LLM

## What it isn't
- Not a chat assistant or an open-ended agent: a run is unattended, with no one answering questions
- Not tied to any service: integrations are MCP servers I add
- Not writing its own memories: those are mine
- Not a way to manage another machine: adding, trusting, editing and deleting are done on the remote itself
- No remotes of remotes: a core shows only its own
- Not a network: how my machines reach each other, SSH keys and HTTPS in front of the relay are mine to set up. Nothing the app runs listens beyond its machine unless I say so
- The relay only reads
- Servers and relays are Linux only
- On Windows, experimental: unsigned, amd64 only, and never a remote

## Not in scope
- **Streams from plugins**: events from an MCP server, beside streams that are programs
- **Programs compiled into a build**, beside the executables I add
- **A program's result starting a prompt**
- **Install links**: one-click links that pre-fill a template or a plugin
- **A Windows core as a remote**
- **More from the relay**: acting from it, and more users who each see some cores
- **Code that checks a routine's output** against rules in its file
