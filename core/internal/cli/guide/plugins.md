# Adding a plugin

A plugin is an MCP server. `%{command} plugins add <name>` starts it, does the handshake and checks its tools first; nothing is added if that fails.

## Adding one
- `--url <url>`: remote; `--auth oauth` (default), `headers` (`--header 'Authorization=Bearer {key}'`) or `none`
- `--command <absolute path>`: local stdio server; `--arg`, `--env NAME=value`
- `--dir <folder>`: a plugin folder, copied into the app
- `--permission <permission>` (with `--url` or `--command`; repeatable): what the OS must allow it (below), kept as `permissions` in its config entry

## A second account
`%{command} plugins add <name> --account-of <plugin>` adds another account of a plugin (built in or added; one that signs in): the same server under `<name>`, with credentials of its own (`%{command} auth login <name>`: its own tokens, secrets and, for a pre-registered OAuth app, its own client ID and secret). It's a plugin like any other: an automation lists it in `autonomator.servers`, beside the first one, and names a tool both offer with its server (`guide automations`). `plugins remove <name>` forgets only its credentials. An account of an account isn't taken

## A plugin folder
`plugin.yaml` and the server (`command: ./server` runs from the copy):

%{file:testdata/notes-server/plugin.yaml}

%{table:manifest}

%{file:testdata/notes-server/main.go}

## Permissions
What the OS must allow a server before its tools can work, declared by the plugin, never by an automation: a folder's `plugin.yaml` `permissions`, a server's `--permission` (its config entry's `permissions`), a Go plugin's `pluginapi.Permission("<name>")` among its `Dependencies`, the one list of what it depends on (its apps too, and the plugins it uses: `pluginapi.Server("<name>")`; an in-process plugin whose list depends on its settings gives it from `InProcess.Dependencies`, called with its host). A config entry for a built-in server replaces the preset's whole list with its `permissions`.
%{table:permissions}

- A prompt needs the permissions of the plugins in its `autonomator.servers` (and `notifications` when it lists `%{notifyTool}`, the app's own tool), and shows them when it's reviewed; a permission a plugin adds later is needed at once, with no new review: a permission is granted or not, never trusted
- The daemon checks them with the OS every minute, as the app (from a terminal the OS would answer for the terminal). One that isn't granted keeps what needs it from running and is its problem from the start, not found when its first run fails
- `%{command} permissions list` shows what's needed, by what, and what the daemon found; `%{command} permissions request <permission>` asks the OS, as the app (macOS asks once; after that it's turned on in System Settings, at the address it prints)
- Only macOS's are checked, and on Linux `input-monitoring` (read access to `/dev/input`); the rest show as not checked on this OS, never as missing

## Rules
- A folder's tools must all declare `readOnlyHint`: `true` runs in dry runs, `false` is a write (intercepted)
- Secrets are `{key}` in env or headers, entered by the person with `%{command} auth login <name>`, never in config or chat

## Then
`%{command} plugins check <name>`, `%{command} mcp tools <name>`, then list `<name>` in an automation's `autonomator.servers` and its tools in `tools`. Go plugins compiled into an app (`core/pluginapi`) need a rebuild: see the engine's repository.
