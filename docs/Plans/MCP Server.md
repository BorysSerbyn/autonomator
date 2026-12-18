Back to [[Home]]. See also: [[Plans/Future|Future plans]] · [[Spec/Technical Decisions|Technical Decisions]]

# The MCP server: one process, fewer tokens

## The problem
- **Memory:** every Claude Code session starts its own `autono mcp serve` over stdio. Each one loads the whole app and builds the full tool list, then runs each call as an `autono <command>` subprocess. Eight sessions came to about 250 MB, about 31 MB each.
- **Tokens:** the server offers 119 tools, about 99 KB of JSON, which is roughly 25k tokens for a client that loads them all.
  - Descriptions are 49 KB: the CLI's full help text and examples.
  - Input schemas are 30 KB.
  - The same verbs are served three times: `automations_*`, `routines_*` and `hooks_*`.
  - Dry runs are 11 tools of their own, and `watchers_*` repeats `streams_*`.
  - Results add more: `status` and the lists answer with their full JSON.

## Decided
- **One process:** the daemon serves MCP over loopback HTTP with a token. Claude Code and Codex connect by URL, and other stdio clients connect through `mcp serve`, which becomes a thin relay to the daemon. Read-only becomes a property of the session (`Host.ConnectApp`, `--read-only`). Sign-in across calls and draining calls in progress move into the daemon, keyed by the MCP session.
- **Fewer tokens.** The target is about 40 tools and under 5k tokens for the list, kept there by a test with a budget.
  - **One tree:** only `automations_*` is served. The CLI keeps its `routines` and `hooks` trees for me.
  - **Dry run is an argument** of the tool that has it.
  - **What Claude has no use for in a chat isn't a tool:** login items, update internals, `paths`, `version` and `watchers`. Each still runs from the CLI.
  - **One-line descriptions,** with the detail in the `guide` tool. Schemas leave out flags that don't apply to a tool.
  - **Read-only and changing tools stay separate,** because the client's approval of each call depends on it.
  - **Answers are compact by default,** with the full JSON on request.
- **The MCP server follows the CLI.** A new command, flag or help text reaches the tools without editing the server. What makes a command a tool, or leaves it out, is said on the command itself, never in a list kept apart from it.
- **Order:** slimming first, as one change, then the one-process work, in phases on a feature branch. Each gets its one review.
- **Decisions this replaces:**
  - "Claude manages routines through the core's own MCP server": every command was a tool by default, with one override table.
  - The 6.6.0 promise of both trees' MCP tools, in "the edge layer".

## Implementation

### Measured
`tools/list` from `main`'s binary, against an empty config:
- **Now:** 119 tools, 98.7 KB: descriptions 48.6 KB, input schemas 30.2 KB, annotations 9.9 KB. The instructions add 1.5 KB.
- **The decided cuts alone** (one tree, dry runs as arguments, login items, update internals, `paths`, `version`, `watchers`, the former `doctor`) leave 69 tools. With the slimming below that's 23.3 KB, about 6k tokens: not enough.
- **With the commands proposed below also left out:** 51 tools, 17.6 KB, plus 1.5 KB of instructions and about 1.3 KB for the `json` argument. That's about 5k tokens at 4 bytes a token. The exact ratio is measured once (below).
- **Memory:** `mcp serve` is 30 MB resident, but only about 8 MB of it is its own: the rest is the binary's code, shared between processes. Package initialisation allocates 2.3 MB. So one process saves about 8 MB a session, and a relay costs a few MB.

### Part 1: fewer tokens, following the CLI
The server keeps deriving tools from the cobra tree at startup (`tools()` in `cli/mcpserve.go`, `newTool` in `cli/tools.go`). Every rule below is either a general rule over the tree, or an annotation on the command or flag it's about, in the file that defines it. The server holds no list of commands.

| Rule | How it's said | A new command gets it |
|---|---|---|
| Which commands are tools | Every runnable, visible command. A command is left out with `notATool(cmd, why)` on itself (exists) | Automatically, as a tool |
| One tree | The `routines` and `hooks` trees are hidden, so the walk already skips them. `formerTools`, `formerCommands`, `formerExtra`, `formerArgs` and `formerTree` (`cli/group.go`) and `formerly` go | Nothing to do |
| Read-only | `readOnly()` on the command (exists). Unmarked means changing, so a command that forgets it asks for approval: forgetting fails safe. It can't be derived, since what a command changes is in its `RunE` | Asks for approval until marked |
| Dry run as an argument | No more variants. Every flag is already an argument, as `serve` does with `dry_run` (`servedTool`). `annReadOnlyWith` stops making tools; `ranReadOnly` keeps using it. In a read-only session, the command's read-only flag is forced and left out of its schema, so the read-only server still serves `automations_catch_up` as its dry run, under the same name | Automatically |
| One-line descriptions | The description is `cmd.Short`, nothing else. A test holds every tool command's `Short` to one line of at most 120 characters; about eight need rewriting, `auth login`'s (345) first. `Long` and `Example` are reached through `guide`, which also takes a tool's name and prints that command's full help | The test fails until its `Short` is short |
| Flags that don't apply | As now: hidden flags, `help`, and the `annNotForMCP` and `annNotForAgents` flag annotations. Shared flags are annotated once, in the helper that adds them (`--local` in `qualified.go`'s list scope). Others where they're defined (`update --ask`, `--detach`; `notifications list --pending`) | Automatically, as an argument |
| Compact answers | Text by default (below); `json: true` adds `--json`. Every command whose output is a contract already has both (`emit`) | Automatically |
| A slim schema | For every tool: no description on a positional argument (`argument <automation>` says nothing its name doesn't); no `additionalProperties` (`checkArgs` still refuses unknown arguments); annotations only `readOnlyHint: true`, since the spec's defaults already make a tool destructive and open-world. This happens in the MCP layer, so `serve.yaml` doesn't change | Automatically |
| Instructions | `mcpInstructions`, rewritten for the new names. A test checks that every tool name it mentions exists, and that it's under 4,096 characters, where Claude Code cuts it | The test fails if a tool it names goes |
| The budget | A test lists the tools over an in-memory session and holds `tools/list` plus the instructions to a byte budget | The test fails when the list outgrows it |

**The manual surface left** is three annotations, each next to what it describes: `notATool` on a command that isn't a tool, `readOnly()` on a command that changes nothing, and `hideFromMCP` on a flag that doesn't apply. `annSignsIn` stays for `auth login`'s sign-in across calls. `annPlainText` goes, since text is the default. `annAfterTool` goes with the update refusal in part 2.

**Commands left out.** Decided: `login-items *`, `update progress|status|notes`, `paths`, `version`, and the former trees. To reach the target I'd also leave out these, each with its reason on the command:
- **The frontends' own:** `notifications delivered|open`, `schedule build|describe`, `start`, `apps open`, `templates outdated|skip`, `streams dismiss` and `usage`. A run, a list or `status` already covers each for Claude.
- **Mine:**
  - `setup`: it needs a terminal, and its problems are in `status`.
  - `remotes add|remove|check`: SSH keys and forced commands.
  - `memory compact`: I review its result.
  - `automations report`: it files an issue in my name.
- **Covered by another:** `settings get` (`settings list`).

**The budget test.** The budget is in bytes, since a test can't tokenise. Phase 1 measures the ratio once: Anthropic's token counting on the finished list, given as tool definitions. The budget is then 5k tokens at that ratio. The test names the largest tools when it fails, so the fix is a shorter `Short`, a hidden flag or a left-out command; raising the budget is a visible line in a diff.

**Compact answers.** A call runs its command without `--json`, and gets what the CLI prints in a terminal (`emit`'s text). A tool takes `json: true` (one property, no description; the instructions say what it does) to add `--json`. `setup`, whose `--json` is its read-only switch, is left out. The log still streams as progress, but it's appended to the result only when the call fails; a call that succeeds keeps only its `warning:` lines. Phase 1 checks each tool's text, so that every value a later call takes (a run's, a notification's or an occurrence's ID, a qualified `<remote>/<name>`) is in it.

**What breaks for existing users:**
- Calls to the old names fail with "unknown tool". That covers `routines_*`, `hooks_*`, `watchers_*`, `doctor`, the `_dry_run` and `_check` tools, `setup_json` and the commands left out. Claude Code's permission rules naming them stop matching, so it asks again.
- 6.6.0's promise of both trees' tools ends (`TestMCPServesEvery660ToolWithItsArguments` and `testdata/mcp-tools-6.6.0.json` go), and the release notes say so.
- Anything that parsed a tool's JSON gets text unless it passes `json: true`: a plugin through `Host.ConnectApp` in an app built on the core, or `TestPluginConnectsToTheApp`.
- `mcp-changes.jsonl` records the new names.
- A session started before the update keeps its old list until it reconnects, as the update note already says.

**Files:** `cli/mcpserve.go`, `cli/tools.go`, `cli/group.go`, `cli/annotations.go`, `cli/guide.go`, the commands' own files for their annotations and `Short`s, and `cli/mcpserve_test.go`. Docs:
- Technical Requirements' "The app's MCP server".
- Agentic Functional Requirements' "Parity with the CLI" and "I stay in control".
- In Technical Decisions:
  - "Claude manages routines through the core's own MCP server" is replaced by a decision on how the server follows the CLI.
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
- The token is made when the file has none and is kept across restarts. The port is kept too: the daemon listens on `127.0.0.1:<saved port>` and saves a free one only when that's taken. A changed port makes the connection node's check see a stale URL, so the connect hook registers the new one.
- Reading and writing the file, and a bearer-guarded loopback listener, go in `internal/mcp`, which knows nothing of the engine or the CLI. The per-run server in `llm/cli.go` (`serveTools`) moves onto the same listener.
- `autono mcp token`, hidden and not a tool, prints the header from the file without loading the app. It fails while the daemon has never run.

**The server in the daemon.**
- `App.Daemon` takes a function to run beside it. Once the daemon holds its lock and listens on its socket, it calls the function's listen step (which binds the port and writes `mcp.json`), then serves it until the daemon stops, and returns only once it has finished. The engine knows nothing of MCP.
- The CLI's `daemon` command passes the MCP server, built as now from `cmd.Root()`: two `*sdk.Server`s, the full one and the read-only one, behind one `sdk.NewStreamableHTTPHandler`. Its `getServer` picks by path, `/mcp` or `/mcp/read-only`, when a session starts, so read-only is the session's for its lifetime.
- The SDK's DNS-rebinding check stays on. `SessionTimeout` is 24 hours, so sessions a client abandoned are bounded.
- A call still runs `autono <command>` as the daemon's child, which asks the daemon over its socket like any command. The tools match the commands because both are the daemon's binary.

**Sessions.**
- **Read-only:** the path above. `mcp serve --read-only` and `Host.ConnectApp` take `/mcp/read-only`. A client that has the token can choose either path, as it can choose `--read-only` today.
- **Sign-in across calls:** the login registry (`cli/mcplogin.go`) moves as it is, keyed by the call's request state. Each pending sign-in keeps its session: a continuation from another session is refused, and the session ending (`ServerSession.Wait`) cancels it. A sign-in pending when the daemon restarts is gone, and `auth_login` says to call it again, as it does for one that timed out.
- **Calls in flight:** one wait group, as now. A session that closes cancels its own calls. When the daemon stops, it closes the listener, cancels every call, waits up to 20 seconds for their commands to answer, then closes the sessions.
- **Idle calls:** the entries registered below set a one-hour timeout (`llm.ToolCallTimeout`, the same as a routine's), so a quiet LLM dry run outlives Claude Code's 5-minute idle limit and Codex's 60-second one.
- **The change log** is appended by the daemon instead of each server. It's a log, not state.

**What a call runs in.** A call's command now runs in the daemon's environment, not the client's:
- **A relative path,** such as `from: automation.yaml`, would resolve against the daemon's folder. When the client offers MCP roots, the session's first root (`ListRoots`) becomes the command's folder. Without one, it runs in the filesystem's root, so a relative path fails rather than finding the wrong file. The instructions say paths are absolute.
- **`auth login`'s fallback** opens a browser from the daemon when the client can't show a URL. On Linux under systemd, that needs the session's display in the daemon's environment; phase 1 checks it.
- **`update` through the daemon** would end with it: systemd kills the unit's cgroup, and on macOS the command loses its stdout. So an update asked by the daemon's own child runs detached, as the automatic one does, with its result as a notification. The engine tells by an environment variable the daemon sets on what it starts, so the MCP side forces no flag.

**`mcp serve`, a relay.**
- For stdio clients (Claude Desktop, anything configured by hand). It reads `mcp.json` and pipes JSON-RPC messages between `sdk.StdioTransport` and `sdk.StreamableClientTransport` at the `Connection` level.
- It doesn't use `withApp`, the tree's tools, an `sdk.Server`, plugins or secrets: that's what keeps it to a few MB. It keeps only the client's `initialize`, the IDs of requests in flight, and whether the daemon is reachable.
- **The daemon restarts:** the relay connects again with backoff and replays the stored `initialize` and `initialized`. It answers requests that were in flight with an error saying the app restarted, and sends the client `notifications/tools/list_changed`, so it lists the new version's tools.
- **The daemon is down,** at start or later: the relay answers on its own. `initialize` gets instructions saying the daemon isn't running and how to start it (`autono login-items start`), `tools/list` is empty, and each call says the same. It keeps trying, and announces the tools once the daemon answers.

**`Host.ConnectApp`** connects to `/mcp/read-only` through `internal/mcp`'s endpoint client, in the daemon's process as anywhere else. `AppServerCommand` goes.

**After an update** (replacing "an MCP server started before an update refuses its tools"): the update restarts the daemon, so every session ends, and reconnecting is what gives a client the new tools.
- **URL clients:** their next request gets a 404 for the session, or a refused connection during the gap. They start a new session, which lists the new tools.
- **The relay:** does the same for its client.
- **What goes:** `replaced()`, `binaryOf`, `continuesLogin`'s exemption, `annAfterTool`, and their tests. A restart that ends a call in flight answers it with an error.
- **To check:** phase 3 checks that Claude Code and Codex really start a new session after a 404 (Questions).

**Registering: `mcp connect` and the connect hook.**
- `llm.MCPServeCommand` becomes the wanted registration: the URL from `mcp.json`, and the helper, `'<link>' --config '<config>' mcp token`. The link is `~/.local/bin` as now, so updates don't break it, and `--config` is there because Codex clears `XDG_CONFIG_HOME`. It's quoted for each OS's shell, in a per-OS file.
- **Claude Code:** `claude mcp add-json --scope user autono '{"type":"http","url":…,"headersHelper":…,"timeout":3600000}'`. It's connected when `.claude.json`'s user-scope `mcpServers.autono` is `http`, has the wanted URL, and has a helper whose command exists.
- **Codex:** `codex mcp remove autono` when it's there. Then the app appends its own `[mcp_servers.autono]` table (`url`, `http_headers_helper`, `tool_timeout_sec = 3600`) to `$CODEX_HOME/config.toml`, else `~/.codex/config.toml`, since no flag sets a helper. It's connected when `codex mcp list --json` lists `autono` as `streamable_http` with the wanted URL and a helper (which it redacts).
- Both are per-version protocol methods, beside `MCPAddArgs` today.
- **Existing registrations** (`… mcp serve` over stdio) fail the check, so the hook replaces them on each machine the first time it runs. Nothing else migrates.
- `mcp connect --json`'s `command` becomes `url` (`make contracts`).
- `mcp connect` from a terminal reads `mcp.json`, and says the daemon isn't running when it can't.

**Phases,** on the feature branch `mcp-daemon`, after part 1 has merged:
1. **The daemon serves MCP.** Done when:
   - `internal/mcp`'s endpoint and loopback listener exist, with `serveTools` on it.
   - `App.Daemon` takes a function to run beside it, and the daemon serves `/mcp` and `/mcp/read-only` with the token.
   - `mcp token` exists.
   - The login registry, the drain and the change log are in the daemon. So are the roots or the root folder as a call's folder, and the detached update for the daemon's children.
   - Tests against an in-process daemon (`enginetest.Daemon`, plus the CLI's MCP function) show: tools listed and a call run over HTTP; a 401 without the token; read-only by path; a call in flight answered when the daemon stops.
   - Docs: Technical Requirements' "The app's MCP server" and "MCP sign-in runs across calls".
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
     - sign in;
     - a silent call of six minutes;
     - restarting the daemon mid-session;
     - an update with a session open.

`concepts.txt` gets the new files, and `make coupling` shows no new cycle. The branch merges into `main` after its one review.

## Questions
- **Dry run as an argument contradicts read-only and changing tools staying separate.** Every `_dry_run` tool and `update_check` is a read-only variant of a changing tool. Merged, a dry run carries the changing tool's annotations, so Claude Code asks before each one, and always allowing `run` would allow real runs too. Part 1 follows the decision as written. Keeping the variants would cost about 500 tokens (5 tools). Which do you want?
- **Which commands to leave out.** Your list reaches 69 tools, about 6k tokens. Mine above reaches 51, about 5k. About 40 would also need some of these: `auth logout`, `memory edit`, `plugins check`, `apps delete`, `mcp call`, `automations dismiss`, `automations backfill`, `settings reset` and `remotes list`. Which do you want?
- **If a client doesn't start a new session after a 404,** a daemon restart leaves it failed until `/mcp`. There are two fallbacks:
  - The SDK's stateless mode: no sessions to lose. But then there's no server-to-client elicitation for clients older than protocol 2026-07-28, no roots, and no per-session capabilities.
  - Registering that client with the relay instead of the URL.
  
  I'd decide once phase 3 has checked the clients.
