Back to [[Home]]. See also [[Guides/Routines|Routines]], [[Spec/Requirements/Functional/Agentic Functional Requirements|Agentic Functional Requirements]].

The app is also an MCP server. Its tools are the commands that making an automation takes: status, automations and runs, the guide, plugins and their tools, and adding, changing, running, firing, stopping and deleting an automation. For everything else, Claude runs the `autono` CLI in its shell (Claude Code, Codex), or tells you which command to run (Claude Desktop). So, asked in plain words, Claude can do almost anything you can with the app.

## Connect it
On the `claude-code` backend, setup connects Claude Code for you: `/mcp` lists `autono` in every folder. On `codex`, it connects Codex the same way. To do it yourself:

```sh
autono mcp connect     # registers the daemon's MCP server, by URL, with Claude Code (user scope)
                         # and, with Codex installed, in Codex's config.toml
```

Both reach the server the daemon serves, which runs as long as the app does, and get its token by running `autono mcp token`. For another MCP client, add a stdio server whose command is `autono mcp serve` (use the full path, `~/.local/bin/autono`, if the client doesn't find it): it passes the client on to the daemon. `mcp serve --read-only` serves only the tools that change nothing.

An update restarts the daemon, and the client's next request starts a new session with it, which has the new version's tools.

## What Claude can do
- Write a routine from your description (it reads `autono guide automations` first): pick its servers and tools, set its schedule and parameters, create it and dry-run it to show you what it would do
- Install templates, add plugins and try them, change settings, through the CLI
- Read your routines, plugins and their tools, run history and outcomes, and explain why something failed (`status --check`)
- Run, start, stop, pause and resume routines, programs too; add and remove memories
- Show hooks and streams, fire a hook with a sample event (a dry run first), pause and stop them
- Show which permissions things need and what the daemon found (`permissions list`), and have macOS ask you for one (`permissions request`): the prompt is yours to answer

## What stays with you
- **Approval**: tools that change something are marked so the client asks you before calling them, and Claude Code asks before each command it runs in its shell
- **Trust**: routines Claude creates start paused and untrusted, and only run for real once trusted ([[Guides/Routines#Trust it|Trust it]]). Claude trusts one, adds a stream or an app, or gives a run `--extra`, only when you ask it to
- **Secrets**: a sign-in Claude starts (`autono auth login`) opens in your browser (an OAuth page, or a local page where you type a key). Keys and tokens never pass through the chat
- **Uninstalling** and the daemon itself are terminal-only

Everything Claude changes through the server's tools is logged in `mcp-changes.jsonl` in the data folder (`autono paths` shows where).

## Inside routines
Routines don't get this server: it's the app's interface for you and Claude, not a plugin. A Go plugin compiled into a build can read it (`Host.ConnectApp`, read-only tools only).
