Back to [[Home]]. See also: [[Plans/Future|Future plans]] · [[Spec/Technical Decisions|Technical Decisions]]

# The MCP server: one process, fewer tokens

Done on the feature branch `mcp-daemon` (#181), which merges into `main` after its review.

## The problem
- **Memory:** every Claude Code session starts its own `autono mcp serve` over stdio. Each one loads the whole app and builds the full tool list, then runs each call as an `autono <command>` subprocess. Eight sessions came to about 250 MB, about 31 MB each.
- **Tokens:** the server offers 119 tools, about 99 KB of JSON, which is roughly 25k tokens for a client that loads them all.
  - Descriptions are 49 KB: the CLI's full help text and examples.
  - Input schemas are 30 KB.
  - The same verbs are served three times: `automations_*`, `routines_*` and `hooks_*`.
  - Dry runs are 11 tools of their own, and `watchers_*` repeats `streams_*`.
  - Results add more: `status` and the lists answer with their full JSON.

## Decided
- **One process:** the daemon serves MCP over loopback HTTP with a token.
  - Claude Code and Codex connect by URL. Other stdio clients connect through `mcp serve`, which becomes a thin relay to the daemon.
  - Read-only becomes a property of the session (`Host.ConnectApp`, `--read-only`).
  - Draining calls in progress moves into the daemon, by MCP session.
  - Signing in isn't a tool: Claude runs `autono auth login`, which opens my browser. So nothing signs in across calls.
- **Few tools: at most about 20, only what I use most.**
  - The set is the basic reads (status, list, show, runs) plus adding, running and deleting, and what those flows need. It's chosen below.
  - Everything else, Claude runs through the `autono` CLI in its shell. The instructions say so, and how to find a command: `autono help`, `autono <command> --help`, `guide`.
  - The list is kept under about 2.5k tokens by a test with a budget.
- **A command is a tool only when it says so on itself** (`mcpTool()`, beside `readOnly()`). There's still no list kept apart from the commands.
  - A new command reaches Claude through the CLI with no edit anywhere.
  - For a marked command, the tool follows the command: its description is the command's short help, its schema is the command's flags (minus those marked as not applying), dry run is one of its arguments, and its answer is compact.
- **Only `automations_*`.** The CLI keeps its `routines` and `hooks` trees for me.
- **Dry run is an argument, and running works out of the box.** Claude dry-runs first by default, and runs straight away when I ask it to. The instructions say so. The approval each dry run then takes, as a call to a changing tool, is accepted.
- **One-line descriptions,** with the detail in `guide` and the CLI's help.
- **Read-only and changing tools stay separate,** because the client's approval of each call depends on it.
- **Answers are compact by default,** with the full JSON on request.
- **Order:** the slimming first, as one change, then the one-process work, in phases on a feature branch. Each gets its one review. If a client doesn't reconnect after a restart, its fallback is decided after phase 3.
- **What Claude does only when I ask, with no guard.** With a shell, Claude can run anything that isn't a tool: trusting (`automations trust <name> --resume --yes`), adding a stream or an app, `run --extra`. Nothing refuses when an agent runs one. If I want Claude to trust an automation for me, it may: the instructions tell it to do these only when I ask. "Trust stays in my terminal" is no longer a rule.
- **Decisions this replaces:**
  - "Claude manages routines through the core's own MCP server": every command was a tool by default, with one override table. Its rejected "Claude uses the CLI through a shell" is now chosen for everything but the core set.
  - The 6.6.0 promise of both trees' MCP tools, in "the edge layer".
  - "MCP sign-in runs across calls".
  - Trusting as mine alone, in "Claude can run programs, but not add or trust one", "Claude can fire hooks, but not add or trust a hook or a stream" and "Claude adds any automation; only I trust"; and `--extra` as never an agent's, in "one `--extra` for a run by hand". Claude does them when I ask.

## Implementation

### Measured
`tools/list` from `main`'s binary, against an empty config:
- **Now:** 119 tools, 98.7 KB: descriptions 48.6 KB, input schemas 30.2 KB, annotations 9.9 KB. The instructions add 1.5 KB.
- **The set below,** slimmed as described: 14 tools, 5.4 KB, with `dry_run` and `json`. With instructions of about 2 KB, that's about 7.5 KB, under 2k tokens at 4 bytes a token. The exact ratio is measured once (below).
- **Memory:** `mcp serve` is 30 MB resident, but only about 8 MB of it is its own: the rest is the binary's code, shared between processes. Package initialisation allocates 2.3 MB. So one process saves about 8 MB a session, and a relay costs a few MB.

### Part 1: few tools, following the CLI

**The set.** Fourteen tools, for the flows I use: write an automation, try it, see how it's doing, and fix or delete it.

| Tool | Read-only | Why it's in |
|---|---|---|
| `status` | yes | Why something is red: the first question |
| `automations_list` | yes | What's there |
| `automations_show` | yes | One automation, with its problems |
| `runs` | yes | How runs went |
| `runs_show` | yes | One run in full: its tool calls and final text |
| `guide` | yes | Read before writing one. It's also the help for clients without a shell |
| `plugins_list` | yes | Which servers an automation can name |
| `mcp_tools` | yes | Which tools a server offers, for an automation's allowlist |
| `automations_create` | no | Adding |
| `automations_update` | no | Fixing |
| `automations_delete` | no | Deleting |
| `run` | no | Running, with `dry_run` |
| `automations_fire` | no | Running a hook with a sample event, with `dry_run`: a hook can't be tried any other way |
| `stop` | no | Stopping a run Claude started that's going wrong, without waiting for its timeout |

Left out and run through the CLI instead, among them:
- **`auth login`:** sign-ins are mine, in my browser, and `autono auth login` opens it from a shell. Leaving it out removes the sign-in across calls (`cli/mcplogin.go`, `annSignsIn`, the login registry and its tests), which part 2 would otherwise have to move into the daemon.
- **Also left out:**
  - `automations check`, since a dry run checks more;
  - `automations logs`, which writes a zip;
  - pausing and resuming;
  - settings, plugins, templates, permissions, memories, notifications and remotes;
  - `update`. Without it, part 2 needs no detached update for the daemon's own children.

**What follows the CLI.**

| Rule | How it's said | A new command or flag gets it |
|---|---|---|
| Which commands are tools | `mcpTool()` on the command, in `cli/annotations.go` beside `readOnly()`. `tools()` keeps only those. `notATool`, `annNoTool`, `annNotReadOnly` and the former-name tables in `cli/group.go` (`formerTools`, `formerCommands`, `formerExtra`, `formerArgs`, `formerTree`, `formerly`) go | A new command isn't a tool. Claude reaches it through the CLI, whose help lists it |
| Read-only | `readOnly()` on the command, as now. A marked command without it is changing, so forgetting it asks for approval: it fails safe. It can't be derived, since what a command changes is in its `RunE` | Nothing to do |
| Dry run as an argument | No more variants. Every flag is already an argument, as `serve` does with `dry_run` (`servedTool`). `annReadOnlyWith` stops making tools; `ranReadOnly` keeps using it | Automatically |
| One-line descriptions | The description is `cmd.Short`. A test holds every marked command's `Short` to one line of at most 120 characters. `guide` also takes a tool's name and prints the command's full help, for clients without a shell | The test fails until it's short |
| Flags that don't apply | As now: hidden flags, `help`, and the `annNotForMCP` and `annNotForTools` (formerly `annNotForAgents`) flag annotations. Shared ones are said once, in the helper that adds them (`--local` and `--remote` in `qualified.go`'s list scope) | Automatically, as an argument |
| Compact answers | Text by default; `json` is the command's own flag, an argument like the others (below) | Automatically |
| A slim schema | No description or `enum` on a positional argument; no `additionalProperties` (`checkArgs` still refuses unknown arguments); annotations only `readOnlyHint: true`, since the spec's defaults make a tool destructive and open-world. This is done in the MCP layer, so `serve.yaml` doesn't change | Automatically |
| Instructions | `mcpInstructions`, rewritten. A test checks that every tool name it mentions exists, and that it's under 4,096 characters, where Claude Code cuts it | The test fails if a tool it names goes |
| The budget | A test lists the tools over an in-memory session and holds `tools/list` plus the instructions to a byte budget | The test fails when the list outgrows it |

**The manual surface** is `mcpTool()` on the fourteen commands, `readOnly()` as today, and a flag annotation where a flag doesn't apply. Each sits next to what it describes. `annPlainText` goes, since text is the default, and so does `annAfterTool`, since `update` isn't a tool.

**The instructions** keep what the app is, what Claude does only when I ask (trusting, adding streams and apps, `--extra`), and what's mine (granting permissions, sign-ins). They add:
- **Dry runs:** dry-run first by default (`run` or `automations_fire` with `dry_run`), and run straight away when I ask for a real run.
- **The CLI:** anything else is the `autono` CLI, run in a shell. `autono help` and `autono <command> --help` list commands and flags, `guide` explains how to write things, and `--json` gives the machine-readable form.
- **A client without a shell** says which command to run and asks me to run it.

**The budget test.** The budget is in bytes, since a test can't tokenise. Phase 1 measures the ratio once: Anthropic's token counting on the finished list, given as tool definitions. The budget is then 2.5k tokens at that ratio, which leaves room for a few more tools. The test names the largest tools when it fails, so the fix is a shorter `Short`, a hidden flag or one tool fewer; raising the budget is a visible line in a diff.

**Compact answers.** A call runs its command without `--json`, and gets what the CLI prints in a terminal (`emit`'s text). A tool takes `json: true` to add `--json`: it's the command's own `--json` flag, so it carries the flag's usage like any other argument. The log still streams as progress, and it's appended to the result whole only when the call fails; a call that succeeds keeps its last 2 KB, so a program's run answers with the end of its output. A real run's answer ends with its run's ID. Phase 1 checks each tool's text, so that every value a later call takes (a run's ID, a qualified `<remote>/<name>`) is in it.

**The shell, now chosen.** What this means:
- **Clients with a shell** (Claude Code, Codex) reach every command, as they always could. Each `autono` call is one Bash approval in Claude Code. Commands that aren't tools (`automations trust`, `streams add`, `--extra`) are guarded by that approval and by the instructions, which say to run them only when I ask. Nothing refuses them (Decided).
- **Clients without a shell** (Claude Desktop, other chat apps) get the fourteen tools. For the rest, Claude names the command for me to run, which is how adding a stream or trusting already works.
- **`Host.ConnectApp`'s read-only plugins** get the eight read-only tools. The decision's example (telling a routine's saved sessions from mine) needs `runs` and `runs_show`, which are there, so no plugin needs a tool the set lacks. No plugin in the core uses it today.

**What breaks for existing users:**
- Calls to the 105 tools that go fail with "unknown tool". Claude Code's permission rules naming them stop matching.
- 6.6.0's promise of both trees' tools ends (`TestMCPServesEvery660ToolWithItsArguments` and `testdata/mcp-tools-6.6.0.json` go), and the release notes say so.
- Anything that parsed a tool's JSON gets text unless it passes `json: true`: a plugin through `Host.ConnectApp` in an app built on the core, or `TestPluginConnectsToTheApp`.
- A chat client without a shell can no longer sign in, change settings, add a plugin, or pause or resume from the chat.
- `mcp-changes.jsonl` records the new names.
- A session started before the update keeps its old list until it reconnects, as the update note already says.

**Files:** `cli/mcpserve.go`, `cli/mcplogin.go` (it goes), `cli/tools.go`, `cli/group.go`, `cli/annotations.go`, `cli/guide.go`, the fourteen commands' files, and `cli/mcpserve_test.go`. Docs:
- Technical Requirements' "The app's MCP server".
- Agentic Functional Requirements: "Parity with the CLI" becomes the core set plus the CLI, and "secrets and sign-ins happen in my browser" now runs through the CLI.
- In Technical Decisions:
  - "Claude manages routines through the core's own MCP server" is replaced by a decision on the marked set and the shell.
  - "MCP sign-in runs across calls" goes.
  - "the edge layer" loses the 6.6.0 promise.

### Part 2: one process

**What the clients take** (checked against their docs and source, December 2026):
- **Claude Code** (2.1.353 here; the app needs 2.1.331):
  - It registers a Streamable HTTP server by URL, with `--header` or, through `claude mcp add-json`, a `headersHelper`: a command, run in a shell for up to 10 seconds, that prints `{"Authorization": "Bearer …"}`.
  - It runs the helper on each connection, and again on a 401 or 403 before retrying once. At user scope it runs without the folder-trust gate.
  - Its transports are stdio, HTTP, SSE and WebSocket: no Unix socket.
  - An HTTP tool call with no response or progress fails after 5 minutes, unless the server's entry has a longer `timeout`.
  - It retries a first connection three times, and a dropped server five times with backoff, then keeps retrying in the background. Its docs don't say what it does with a 404 for a session that's gone.
- **Codex** (the app needs 0.171):
  - `codex mcp add <name> --url <url> [--bearer-token-env-var]` registers a Streamable HTTP server.
  - Its config takes `http_headers_helper`, a command string run by `sh -c` for up to 10 seconds, its headers cached for the connection and fetched again once on a 401 or 403. Its environment is cleared down to `HOME`, `PATH`, `USER`, `SHELL`, `LANG`, `TMPDIR` and a few more, so no `XDG_CONFIG_HOME`.
  - No command-line flag sets the helper.
  - `tool_timeout_sec` defaults to 60. Today's stdio registration doesn't set it, so a call longer than a minute is already cut off.
  - No Unix socket.

So the server is on loopback TCP, and the token reaches each client through a helper. It's never written into their config.

**The endpoint and its token.**
- `mcp.json` in the data folder (`Layout.MCPEndpoint()`, mode 0600) holds the URL and a random 32-byte token. The daemon writes it once it's listening.
- The token is new at each start. The port is kept: the daemon listens on `127.0.0.1:<saved port>` and saves a free one only when that's taken. A changed port makes the connection node's check see a stale URL, so the connect hook registers the new one.
- Reading and writing the file, and a bearer-guarded loopback listener, go in `internal/mcp`, which knows nothing of the engine or the CLI. The per-run server in `llm/cli.go` (`serveTools`) uses the same listener code, on a port and token of its own, so a run's token never reaches the server with the app's tools.
- `autono mcp token <url>`, hidden and not a tool, prints the header from the file without loading the app. It fails while the daemon has never run, and for a URL the daemon no longer serves, so a client still registered on a port the daemon left never sends the token to whatever holds it.

**The server in the daemon.**
- `App.Daemon` takes a function to run beside it. Once the daemon holds its lock and listens on its socket, it calls the function's listen step (which binds the port and writes `mcp.json`), then serves it until the daemon stops, and returns only once it has finished. The engine knows nothing of MCP.
- The CLI's `daemon` command passes the MCP server, built as now from `cmd.Root()`: two `*sdk.Server`s, the full one and the read-only one, behind one `sdk.NewStreamableHTTPHandler`. Its `getServer` picks by path, `/mcp` or `/mcp/read-only`, when a session starts, so read-only is the session's for its lifetime.
- The SDK's DNS-rebinding check stays on. `SessionTimeout` is 24 hours, so sessions a client abandoned are bounded.
- A call still runs `autono <command>` as the daemon's child, which asks the daemon over its socket like any command.

**Sessions.**
- **Read-only:** the path above. `mcp serve --read-only` and `Host.ConnectApp` take `/mcp/read-only`. A client that has the token can choose either path, as it can choose `--read-only` today.
- **Calls in flight:** a session that closes cancels its own calls. When the daemon stops, it closes the listener, cancels every call, waits up to 20 seconds for the requests in flight to be answered, then closes the sessions.
- **Idle calls:** the entries registered below set a one-hour timeout (`llm.ToolCallTimeout`, the same as a routine's), so a quiet LLM dry run outlives Claude Code's 5-minute idle limit and Codex's 60-second one.
- **The change log** is appended by the daemon instead of each server. It's a log, not state.
- **A relative path,** such as `automations_create`'s `from: automation.yaml`, would resolve against the daemon's folder. MCP roots, which would name the client's folder, are deprecated (SEP-2577), so a call runs in the filesystem's root, and a relative path fails rather than finding the wrong file. The instructions say paths are absolute.

**`mcp serve`, a relay.**
- For stdio clients (Claude Desktop, anything configured by hand). It reads `mcp.json` and pipes JSON-RPC messages between `sdk.StdioTransport` and `sdk.StreamableClientTransport` at the `Connection` level.
- It doesn't use `withApp`, the tree's tools, an `sdk.Server`, plugins or secrets: that's what keeps it to a few MB. It keeps only the client's `initialize`, the IDs of requests in flight, and whether the daemon is reachable.
- **The daemon restarts:** the relay connects again with backoff and replays the stored `initialize` and `initialized`. It answers requests that were in flight with an error saying the app restarted, and sends the client `notifications/tools/list_changed`, so it lists the new version's tools.
- **The daemon is down,** at start or later: the relay answers on its own. `initialize` gets instructions saying the daemon isn't running and how to start it (`autono login-items start`), then the server's own, since the client keeps them for the session; `tools/list` is empty, and each call says the same. It keeps trying, and announces the tools once the daemon answers.

**`Host.ConnectApp`** connects to `/mcp/read-only` through `internal/mcp`'s endpoint client, in the daemon's process as anywhere else. `AppServerCommand` goes.

**After an update** (replacing "an MCP server started before an update refuses its tools"): the update restarts the daemon, so every session ends, and reconnecting is what gives a client the new tools.
- **URL clients:** their next request gets a 404 for the session, or a refused connection during the gap. They start a new session, which lists the new tools.
- **The relay:** does the same for its client.
- **What goes:** `replaced()`, `binaryOf`, `annAfterTool`, and their tests. A restart that ends a call in flight answers it with an error.
- **Checked in phase 3:** Claude Code 2.1.353 and Codex 0.179.0 both start a new session after the 404, and the call goes through, so neither needs a fallback. Each ran a real session against a stand-in model, with the daemon restarted between two calls. Codex logs that it couldn't delete the old session, which is harmless.

**Registering: `mcp connect` and the connect hook.**
- `llm.MCPServeCommand` becomes the wanted registration: the URL from `mcp.json`, and the helper, `'<link>' --config '<config>' mcp token '<url>'`. The link is `~/.local/bin` as now, so updates don't break it, and `--config` is there because Codex clears `XDG_CONFIG_HOME`. It's quoted for each OS's shell, in a per-OS file: on Windows, double quotes for `cmd.exe`, which Codex runs it with.
- **Claude Code:** `claude mcp add-json --scope user autono '{"type":"http","url":…,"headersHelper":…,"timeout":3600000}'`. It's connected when `.claude.json`'s user-scope `mcpServers.autono` is `http`, has the wanted URL, and has the wanted helper.
- **Codex:** `codex mcp remove autono` when it's there. Then the app appends its own `[mcp_servers.autono]` table (`url`, `http_headers_helper`, `tool_timeout_sec = 3600`) to `$CODEX_HOME/config.toml`, else `~/.codex/config.toml`, since no flag sets a helper. It's connected when that file's `[mcp_servers.autono]` table has the wanted URL and helper, read from the file, since `codex mcp list` hides the helper.
- Both are per-version protocol methods, beside `MCPAddArgs` today.
- **Only the default config's daemon** registers on its own, so a test's or a development daemon never takes the registration from the real one. `mcp connect` registers any config it's given.
- **Existing registrations** (`… mcp serve` over stdio) fail the check, so the hook replaces them on each machine the first time it runs. Nothing else migrates.
- `mcp connect --json`'s `command` becomes `url` (`make contracts`).
- `mcp connect` from a terminal reads `mcp.json`, and says the daemon isn't running when it can't.

**Phases,** on the feature branch `mcp-daemon`, after part 1 has merged:
1. **The daemon serves MCP.** Done when:
   - `internal/mcp`'s endpoint and loopback listener exist, with `serveTools` on it.
   - `App.Daemon` takes a function to run beside it, and the daemon serves `/mcp` and `/mcp/read-only` with the token.
   - `mcp token` exists.
   - The drain, the change log, and the filesystem's root as a call's folder are in the daemon.
   - Tests against an in-process daemon (`enginetest.Daemon`, plus the CLI's MCP function) show: tools listed and a call run over HTTP; a 401 without the token; read-only by path; a call in flight answered when the daemon stops.
   - Docs: Technical Requirements' "The app's MCP server".
2. **`mcp serve` relays, and `Host.ConnectApp` connects by URL.** Done when:
   - Over stdio pipes to a test daemon: tools are listed; after a restart the client gets `list_changed` and calls work; with the daemon down, `initialize` says why, the list is empty and a call says why.
   - The update refusal is gone, and a new decision replaces "an MCP server started before an update refuses its tools".
   - The relay's private memory is measured and stated.
3. **Registration.** Done when:
   - `mcp connect` and the hook register Claude Code and Codex by URL and helper, and the checks read them. The stand-in CLIs in tests cover both, and a stdio registration is replaced.
   - The contract has changed.
   - The decision "the daemon connects Claude Code to the app's MCP server, without asking" is amended.
   - Checked by hand with the real Claude Code and Codex:
     - connect, list and call;
     - a silent call of six minutes (left to normal use: it needs a real model session);
     - restarting the daemon mid-session;
     - an update with a session open (an update is that restart, by the new binary).

`concepts.txt` gets the new files, and `make coupling` shows no new cycle. The branch merges into `main` after its one review.

