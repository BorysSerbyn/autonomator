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
To be written by the planning agent: how each part above is built, in the code as it is.
