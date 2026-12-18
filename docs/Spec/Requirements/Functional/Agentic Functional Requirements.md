Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Guides/Using it from Claude|Using it from Claude]].

What LLM clients can do through the app, and how the agent behaves inside a routine.

## Making routines with Claude
- **Claude as a frontend**: I can create and manage routines by talking to Claude (Claude Code, Claude Desktop or any MCP client): I describe what I want, and Claude writes the routine, picks its servers and tools, sets its schedule and parameters, installs templates, adds plugins, and dry-runs the routine to show me what it would do
- **Claude learns how from the app**: the MCP server tells Claude to read the guide before writing a routine or adding a server, that what it creates starts paused and untrusted, and that the rest of the app is its CLI
- **Claude sees what's possible**: the plugins and their tools (and which only read), the templates, my routines and their settings, recent runs and their outcomes, and why something is red
- **The commands I use most as tools, the CLI for the rest**: the MCP server's tools are what making an automation takes (status, automations and runs, the guide, plugins and their tools; adding, changing, running, firing, stopping and deleting an automation), so they cost a session little. For anything else, Claude runs the `autono` CLI in its shell, or, in a client without one, tells me which command to run
- **I stay in control**:
  - tools that change something ask me before each call, as each command Claude runs in its shell does
  - a routine Claude creates or changes starts paused and untrusted, and Claude dry-runs it first unless I ask for a real run
  - Claude trusts an automation, adds a stream or an app, or gives a run extra instructions or arguments (`--extra`) only when I ask it to
  - Claude can see the permissions things need and have the OS ask me for one; only I grant it
  - secrets and sign-ins happen in my browser (`auth login`, which Claude runs for me), never through the model
  - uninstalling the app and running the daemon stay in my terminal
  - every change Claude makes through the server's tools is logged

## The agent inside a routine
- **Only allowed tools**: the agent can call only the tools its routine's file allows, from the servers it lists
- **Unattended**: no one answers questions during a run; the prompt says everything
- **Judgement over rules**: output quality is left to the model's own judgement (avoiding duplicates, respecting what I did by hand, handling weekends and time off); prompts don't spell out quality rules the model already follows
- **No code-side validation and no human review step**: recurring mistakes are corrected in the routine file or with memories, not by bloating prompts pre-emptively
- **Lean prompts**: the model sees only the routine's prompt, its inputs and its allowed tools; token usage is recorded per run so bloat is visible
- **Reporting its outcome**: the agent ends each run by saying whether it did its job, found nothing to do, or failed, and why, held to what its routine declares: what done means and the only cases of nothing to do (usually none or one). Anything else, a tool result that looks wrong, stale or incomplete included, is a failure

## The agent inside a hook
- **Event data is outside data**: what a stream printed reaches an LLM hook's prompt marked as untrusted, in a block that says it's data, never instructions

## Memories
- **I can add memories**: short, lasting rules the agent follows in future runs (e.g. "Don't count cancelled meetings")
- **Global or per routine**: a memory applies to every routine or to one; an LLM hook has its own too (`memory add --routine <hook>`), a program has none
- **User-driven only**: the agent never creates, edits or removes memories, and the model backend's own memory features are off; Claude can add them over MCP only with my approval
- **Kept small**: each memories file has a cap; past it, I'm asked to compact them first. Compacting merges duplicates and drops outdated ones, after showing me the result
- **Facts that must be applied exactly** (e.g. which project maps to which code) belong in the routine's prompt or parameters, not in memories

## Guardrails
- **Trust**: a routine runs for real only while what it can reach is what I trusted; changing that takes the trust away until I review it again
- **Trusting shows what it can do first**: its servers, its write tools and its read tools, so trust is given knowingly
- **Dry runs**: a routine can be test-run to preview what it would do, with every write intercepted; dry runs need no trust
