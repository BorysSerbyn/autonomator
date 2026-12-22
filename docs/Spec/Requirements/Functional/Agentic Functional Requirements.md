Back to [[Home]]. See also [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]], [[Guides/Using it from Claude|Using it from Claude]].

What LLM clients can do through the app, and how the agent behaves inside a run.

## Making automations with Claude
- **I describe what I want** to Claude (or any MCP client), and it writes the automation, picks its servers and tools, sets its schedule and parameters, installs templates, adds plugins, and dry-runs it to show me what it would do
- **It learns how from the app**: the server tells it to read the guide first, that what it creates starts paused and untrusted, and that the rest of the app is its CLI
- **It sees what's possible**: plugins and their tools, templates, my automations and their settings, recent runs, and why something is red
- **The commands I use most are tools**, so a session costs little; for the rest it runs the `autono` CLI in its shell, or, without one, tells me which command to run
- **I stay in control**:
  - tools that change something ask me before each call
  - it dry-runs an automation first unless I ask for a real run
  - it trusts an automation, adds a stream or an app, or gives a run something extra only when I ask
  - it can have the OS ask me for a permission; only I grant it
  - secrets and sign-ins happen in my browser, never through the model
  - uninstalling the app and running the daemon stay in my terminal
  - every change it makes through the server's tools is logged

## The agent inside a run
- **Only the tools its file allows**, from the servers it lists
- **Unattended**: no one answers questions, so the prompt says everything
- **Judgement over rules**: quality is left to the model, and prompts don't spell out what it already does well. No code checks its output and no person reviews it first; a mistake that keeps coming back is fixed in the file or with a memory
- **Lean prompts**: it sees the prompt, its inputs and its tools; the tokens used are recorded per run
- **It reports its outcome**: done, nothing to do, or failed, and why, held to what its file says done means and the only cases of nothing to do. Anything else is a failure, a tool result that looks wrong, stale or incomplete included
- **An event's data is outside data**: it reaches a hook's prompt marked as data, never as instructions

## Memories
- **Short, lasting rules I add** (e.g. "Don't count cancelled meetings"), for every prompt or for one
- **Only mine**: the agent never writes them, and the backend's own memory is off. Claude adds one over MCP only with my approval
- **Kept small**: past a limit I'm asked to compact them, and shown the result first
- **Facts that must be applied exactly** belong in the prompt or its parameters

## Guardrails
- **Trust shows what it can do first**, and ends when that changes ([[Spec/Requirements/Functional/Functional Requirements#Trust|Trust]])
- **A dry run** of a prompt shows what it would do, with every write held back, and needs no trust
