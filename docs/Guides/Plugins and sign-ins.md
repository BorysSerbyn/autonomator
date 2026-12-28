Back to [[Home]]. See also [[Guides/Adding a plugin|Adding a plugin]], [[Guides/Writing a routine|Writing a routine]].

Routines get their tools from plugins: MCP servers. A routine names the servers it uses in `autonomator.servers` ([[Guides/Writing a routine|Writing a routine]]); you sign in to the ones that need it once, and the app keeps the credentials in the Keychain (on Linux, the Secret Service keyring).

```sh
autono plugins list                # every server routines can use
autono auth status                 # which are signed in
autono auth login <server>         # sign in
autono auth logout <server>        # forget its credentials
autono plugins check [<server>]    # have the daemon list its tools now: what routines would get
autono plugins trust <server>      # review one you put in by hand, or changed: nothing of it runs before
autono mcp tools <server>          # its tools (--json marks the read-only ones)
autono mcp call <server> <tool> '<json args>'   # call one tool by hand (writes run for real)
```

`auth login` opens your browser for OAuth sign-ins and asks for keys and tokens in the terminal; with `--browser` it asks for them on a local page instead. `autono setup` and Setup in the app offer a sign-in for each server your routines use. Sign-ins are refreshed automatically; when one can't be, runs end with "needs a sign-in" and you run `auth login` again.

## Two accounts of one service
In two Slack workspaces (or with two Google or Linear accounts), add the second as an account of the first, then sign in to it with its own credentials:

```sh
autono plugins add slack-work --account-of slack
autono auth login slack-work       # its own sign-in (its own app's client ID and secret, when the service needs one)
```

A routine can use both (`autonomator.servers: [slack, slack-work]`); a tool both offer is listed with its server, `slack/slack_search` and `slack-work/slack_search` (`autono guide automations`). `plugins remove slack-work` forgets only that account's credentials.

## Model backend
Routines run on one of three backends, or none, set with `autono settings set llm.backend <name>` (or chosen in `autono setup`):

- **`claude-code`** (recommended): Claude Code on your Claude plan. Install [Claude Code](https://claude.com/claude-code) and sign in to it (run `claude` once). If scheduled runs say Claude Code isn't logged in, run `claude setup-token` and store its token with `autono auth login claude-code`
- **`api`** (the default): a model API with your key (below). On Anthropic's API (the default URL) it's paid per token
- **`codex`** (experimental, untested: it has run only against a stand-in for OpenAI's API, never OpenAI itself; prefer `claude-code` or `api` on Anthropic's API): OpenAI's [Codex CLI](https://developers.openai.com/codex/cli) on your Codex sign-in (a ChatGPT plan or an OpenAI API key). Install it and run `codex login` once; the app uses that sign-in and keeps none of its own. Runs don't load your Codex `config.toml`, and read the sign-in from `~/.codex/auth.json` (Codex's default), not from the system keyring
- **`none`**: no model, for a machine that only runs programs, program hooks and streams. LLM routines and prompt hooks can't be added, installed or run, and templates list only what runs without a model; setting a backend later turns them on

Claude Code and the API each have their own usage limit ([[Guides/Settings#Usage limit|Usage limit]]).

### A model API
On `api`, routines run on the model API at `llm.api.url`. Anthropic's API (`https://api.anthropic.com`, the default) speaks its own protocol; any other URL speaks OpenAI's Chat Completions protocol: OpenAI's (`https://api.openai.com/v1`), a hosted one (DeepSeek, Qwen on DashScope, Kimi on Moonshot, ...) or your own server (Ollama, llama.cpp's `llama-server`, vLLM, LM Studio). OpenAI-compatible ones are experimental and untested: tried only against a stand-in for the API and small models on Ollama, never with real work.
- **The URL**: `llm.api.url`. For Ollama on this machine, `http://localhost:11434/v1`; install Ollama and pull a model yourself first (`ollama pull qwen3:8b`)
- **The model**: `llm.api.model`, its name on that API (`claude-sonnet-5-5`, `gpt-5.5`, `qwen3:8b`). When set, every routine runs on it, whatever model its file names, unless that names a model for the URL's protocol (`anthropic/<model>` on Anthropic's API, `openai/<model>` on any other; a model whose name has a slash is `openai/org/model`). Empty, each routine runs on its own model, so on a server other than Anthropic's set one. Pick one that calls tools: routines need it to, and small models often don't, or call them wrong
- **Its API key**: `autono auth login api`, kept for the URL's protocol, so an Anthropic key is never sent elsewhere. Anthropic's API needs one; others only when the server asks (hosted ones do; Ollama doesn't)
- `autono setup` asks for the URL (`autono setup --backend` changes it later) and, on a server other than Anthropic's, lists its models to pick from; `autono automations check` asks such a server whether it answers and has the model. Only runs on Anthropic's API have a price and a usage limit
- **An app that serves it**: `llm.api.app` names an app ([[Guides/Settings|Settings]]) that runs the server on this machine. It's kept open, a run opens it first, and the backend is red while it's closed
- **Apple Intelligence**, on a Mac with Apple silicon and macOS 26 or later: turn it on in System Settings, run `autono setup --backend`, choose `api`, then Apple Intelligence. It runs through [apfel](https://github.com/Arthur-Ficial/apfel), a third-party server for the model built into macOS. Setup installs it with Homebrew if you agree, adds it as the app `apfel`, and asks you to trust its scripts. Don't start it with `brew services` too: the app keeps it open. The model is small and holds 4096 or 8192 tokens in all (`apfel --model-info` says), so it suits short prompts with few tools. apfel uses Ollama's port: quit Ollama first. Experimental and untested
- **Former names** still work: the `claude-api` and `local` backends (`local` keeps its server, Ollama's URL if none was set), the `llm.local.*` and `llm.openai-compat.base-url` settings, `auth login anthropic`, `local` and `openai-compat`, and `local/<model>` and `openai-compat/<model>` models

## No plugin ships with the app
The app ships with no integrations and no plugin: every plugin is a server you add (`autono guide plugins`, [[Guides/Adding a plugin|Adding a plugin]]). A routine's desktop notifications come from the app's own tool, `notify_me`, which needs no server ([[Guides/Writing a routine|Writing a routine]]).

## Signing in to what you add
What `auth login <server>` asks for depends on how the server was added:

| Server | Sign-in |
|---|---|
| Remote, OAuth (the default) | Opens the browser; tokens are kept and refreshed |
| Remote, OAuth without automatic client registration (`oauthClient`) | Asks for your own OAuth app's client ID and secret the first time, then opens the browser |
| Remote, API key in a header (`auth: headers`) | Asks for each `{secret}` its headers reference |
| Remote, public (`auth: none`) | Nothing |
| Local command | Asks for each `{secret}` its `env` references; a server with `pairing` connects first so it can show its own approval, then asks for the credential it gave you |

A server may only offer some tools once you've granted it the right scopes; if a routine's tool is missing, check the server's scopes and sign in again.
