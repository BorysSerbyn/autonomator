Back to [[Home]]. See also [[Guides/Plugins and sign-ins|Plugins and sign-ins]], [[Guides/Writing a routine|Writing a routine]].

A plugin is any MCP server: one that exists, or one you write. How to add one is in the app itself:

```sh
autono guide plugins
```

It covers the three ways `autono plugins add <name>` adds a server (`--url`, `--command`, `--dir`), a minimal plugin folder with its `plugin.yaml`, the permissions a server can declare, the annotation and secret rules, and the commands to check it. `plugins add --help` lists every flag. `autono plugins remove <name>` takes a server out again and forgets its credentials. `autono plugins add <name> --account-of <plugin>` adds a second account of a plugin, signed in with its own credentials (`auth login <name>`). Names are lowercase letters, digits and dashes.

## Plugin folders
- The folder is copied into the app, so where it was written doesn't matter; the server runs from the copy, which is its working directory. `--replace` installs a new version (the old one stays if the new one fails its trial); `plugins remove` deletes the copy
- `plugins add` tries the server first: it must start, complete the MCP handshake and offer at least one tool, each with an object input schema and a name used once. Other servers' tools without annotations are only a warning, and count as writes
- A server that needs credentials is tried as far as it can be; sign in with `auth login <name>`, then `plugins check <name>` tries it fully
- `pairing` is for local apps that approve clients themselves and then show a credential once: `auth login` connects first so the app can ask, then asks you to paste the credential

## By hand
A plugin is a folder, `plugins/<name>/` in the data folder (`autono paths` shows where), holding a `plugin.yaml`; the folder's name is the plugin's. One you write there yourself is picked up, an edit is taken in, and deleting the folder removes the plugin. Unknown or misspelled fields are an error, shown on that plugin alone. Secrets are `{secret-key}` references in `env` or `headers`, asked for by `autono auth login <name>`.

A plugin put there by hand isn't trusted, and nothing of it runs until it is: `autono plugins trust <name>` shows what it runs or connects to, and asks. So does trusting a routine that uses it. Changing its `plugin.yaml`, its command or a script its `args` name takes the trust away again. Then `autono plugins check <name>` tries the server.

### Local command (stdio)

```yaml
# plugins/notes/plugin.yaml
command: /usr/local/bin/notes-mcp   # an absolute path, a command on your PATH, or ./server in the folder
args: [--read-only]
env:
  NOTES_TOKEN: "{notes-token}"   # asked for by `auth login notes`
  NOTES_MODE: fast               # plain values are fine too
permissions: [full-disk-access]  # what macOS must allow it (`guide plugins` lists them)
```

A server's `permissions` (or `--permission` when adding it) are what routines using it need too: their review lists them, and they don't run while one isn't granted.

### Remote server
Each of these is the `plugin.yaml` of a plugin of its own.

```yaml
# OAuth (the default): `auth login` opens the browser; tokens are refreshed automatically.
url: https://example.com/mcp
scopes: [read]                  # optional
```

```yaml
# OAuth for servers without automatic client registration: use your own app's credentials.
# `auth login` asks for both keys the first time; the app must allow http://localhost:<redirectPort>/callback.
url: https://chat.example.com/mcp
oauthClient: {clientIdKey: chat-client-id, clientSecretKey: chat-client-secret, redirectPort: 8976}
```

```yaml
# API key in a header.
url: https://wiki.example.com/mcp
auth: headers
headers:
  Authorization: "Bearer {wiki-api-key}"
```

```yaml
# Public server (no sign-in), optionally with plain headers.
url: https://public.example.com/mcp
auth: none
```

```yaml
# Older servers that use the HTTP+SSE transport (headers or none auth).
url: https://legacy.example.com/sse
transport: sse
auth: headers
headers: {X-API-Key: "{legacy-key}"}
```

### Another account

```yaml
# plugins/slack-work/plugin.yaml
accountOf: slack
```
