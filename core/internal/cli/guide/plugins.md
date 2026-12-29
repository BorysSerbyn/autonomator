# Adding a plugin

A plugin is an MCP server. Each is a folder of its own, `plugins/<name>/` in the data folder (`%{command} paths`), with a `plugin.yaml` that says how it's reached: a local command, a URL, or a server whose code is in the folder. The folder's name is the plugin's name. A folder put there is picked up, an edit is taken in, and a folder deleted is a plugin removed.

## Adding one
`%{command} plugins add <name>` starts the server, does the handshake and checks its tools first, then writes the folder; nothing is added if that fails. It runs the server's code and trusts it, so add one only when the user asks.
- `--url <url>`: remote; `--auth oauth` (default), `headers` (`--header 'Authorization=Bearer {key}'`) or `none`
- `--command <absolute path>`: local stdio server; `--arg`, `--env NAME=value`
- `--dir <folder>`: a folder with a `plugin.yaml`, copied into the app
- `--permission <permission>` (with `--url` or `--command`; repeatable): what the OS must allow it (below)

`%{command} plugins remove <name>` deletes the folder and forgets its credentials.

## Its folder
`plugin.yaml` beside the server it starts (`command: ./server` is inside the folder):

%{file:testdata/notes-server/plugin.yaml}

%{table:pluginFields}

%{file:testdata/notes-server/main.go}

## Trust
- A plugin put in `plugins/` by hand isn't trusted, and nothing of it runs (its check included) until it is: `%{command} plugins trust <name>` shows what it runs or connects to and asks (`--check` only shows it). Trusting an automation that uses it trusts it too
- The trust is in its `plugin.yaml` and the code of its folder it names: its `command`, and each script in its `args` (a file with a script's extension, such as `.py` or `.js`, or with none). A change to one takes the trust away, and so does a link that leads elsewhere
- Nothing else in the folder is covered: neither the modules a script loads, nor data its `args` name (`notes.db`, `config.json`), so the server can write there. One that rewrites its own script needs trusting again each time

## A second account
`%{command} plugins add <name> --account-of <plugin>` adds another account of a plugin (one that signs in): a `plugin.yaml` that says only `accountOf: <plugin>`, so the same server under `<name>`, with credentials of its own (`%{command} auth login <name>`: its own tokens, secrets and, for a pre-registered OAuth app, its own client ID and secret). It's a plugin like any other: an automation lists it in `autonomator.servers`, beside the first one, and names a tool both offer with its server (`guide automations`). `plugins remove <name>` forgets only its credentials. An account of an account isn't taken. It runs what its plugin says, so it's trusted for that too: a change to the plugin takes the trust away from both

## Permissions
What the OS must allow a server before its tools can work, declared by the plugin, never by an automation: `permissions` in its `plugin.yaml`.
%{table:permissions}

- A prompt needs the permissions of the plugins in its `autonomator.servers` (and `notifications` when it lists `%{notifyTool}`, the app's own tool), and shows them when it's reviewed
- The daemon checks them with the OS every minute, as the app (from a terminal the OS would answer for the terminal). One that isn't granted keeps what needs it from running and is its problem from the start, not found when its first run fails
- `%{command} permissions list` shows what's needed, by what, and what the daemon found; `%{command} permissions request <permission>` asks the OS, as the app (macOS asks once; after that it's turned on in System Settings, at the address it prints)
- Only macOS's are checked, and on Linux `input-monitoring` (read access to `/dev/input`); the rest show as not checked on this OS, never as missing

## Datasets
A server that reads or writes a dataset names it in its `plugin.yaml` (`datasets: [field-notes]`) and runs the app's commands for it, which it finds by its environment: `"$%{appEnv}" --config "$%{configEnv}" datasets files …` (`%{command} guide datasets`). An automation that uses the plugin doesn't run while the dataset can't be used, and trusting the automation, or the plugin with `plugins trust`, trusts the dataset too. `plugins add` trusts only the plugin. An account uses the datasets of its plugin.

## Values an automation fixes
An automation can fix an argument of its plugin's tools, such as `project: acme`, so that its model can't use another (`%{command} guide automations`, Fixed values). The server gets it as an argument like any other, and needn't know. For it to work, each tool takes the argument, under one name, at the top of its input schema, and uses nothing outside of it: a tool that takes a path or an id of anything, whatever the project, isn't held by it.

## With a template
A template can bring a plugin (`plugin.yaml` in its folder, with its code), and one that brings an automation brings the plugins it lists. A plugin that comes that way isn't started or tried when it's installed, and isn't trusted: it's first started once it, or an automation that uses it, is trusted.

## Rules
- A server that runs a file of its own folder must declare `readOnlyHint` on every tool: `true` runs in dry runs, `false` is a write (intercepted)
- Secrets are `{key}` in env or headers, entered by the person with `%{command} auth login <name>`, never in a file or chat

## Then
`%{command} plugins check <name>`, `%{command} mcp tools <name>`, then list `<name>` in an automation's `autonomator.servers` and its tools in `tools`.
