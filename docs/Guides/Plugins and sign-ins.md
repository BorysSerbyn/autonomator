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

## Providers
A **provider** is something that runs your routines, a file of its own in `providers/`. Set up as many as you like, with `autono providers add` or `autono setup --provider`. None is the default: each routine lists the ones it can run on, in order, and runs on the first that's set up and enabled ([[Guides/Writing a routine#Providers and models|Providers and models]]). The kinds are:

- **`claude-code`** (recommended): Claude Code on your Claude plan. Install [Claude Code](https://claude.com/claude-code) and sign in to it (run `claude` once). If scheduled runs say Claude Code isn't logged in, run `claude setup-token` and store its token with `autono auth login claude-code`
- **A model API** with your key (below), under a name such as `anthropic` or `ollama`. Anthropic's is paid per token
- **`codex`** (experimental, untested: it has run only against a stand-in for OpenAI's API, never OpenAI itself; prefer `claude-code` or Anthropic's API): OpenAI's [Codex CLI](https://developers.openai.com/codex/cli) on your Codex sign-in (a ChatGPT plan or an OpenAI API key). Install it and run `codex login` once; the app uses that sign-in and keeps none of its own. Runs don't load your Codex `config.toml`, and read the sign-in from `~/.codex/auth.json` (Codex's default), not from the system keyring
- **None**, for a machine that only runs programs, program hooks and streams: `autono settings set llm.needs-provider false` says so, and having none enabled is no longer a problem. LLM routines and prompt hooks can't be added, installed or run, and templates list only what runs without a model; adding or enabling a provider later turns them on

`autono providers list` shows them, each with its problems, its usage and what uses it, and `providers check` checks them now. A provider with a problem is yellow, and red once a routine or hook that's on uses it. `autono auth login claude-code --browser` and `auth login codex` sign in to those two. `providers disable <name>` keeps one from being used without losing its file or key, `enable` turns it back on, and `remove` deletes both.

Claude Code and Anthropic's API each have their own usage limit ([[Guides/Settings#Usage limit|Usage limit]]).

### A model API
Add one with `autono providers add <url>` (`--name` chooses its name, which is otherwise its server's), or in `autono setup --provider`; adding one leaves the others as they are. Anthropic's API (`https://api.anthropic.com`) speaks its own protocol; any other URL speaks OpenAI's Chat Completions protocol: OpenAI's (`https://api.openai.com/v1`), a hosted one (DeepSeek, Qwen on DashScope, Kimi on Moonshot, ...) or your own server (Ollama, llama.cpp's `llama-server`, vLLM, LM Studio). OpenAI-compatible ones are experimental and untested: tried only against a stand-in for the API and small models on Ollama, never with real work.
- **For Ollama** on this machine, the URL is `http://localhost:11434/v1`; install Ollama and pull a model yourself first (`ollama pull qwen3:8b`)
- **The model**: `providers.<name>.model`, its name on that API (`claude-sonnet-5-5`, `gpt-5.5`, `qwen3:8b`) or a family. A routine runs on it unless its own list names another for this provider. Pick one that calls tools: routines need it to, and small models often don't, or call them wrong
- **Its API key**: `autono auth login <name>`, kept for that provider and its server's address, so it's never sent elsewhere; after changing the server, enter its key again. Anthropic's API needs one; others only when the server asks (hosted ones do; Ollama doesn't)
- `autono setup --provider` lists the ones it knows and asks for the URL of any other. On a server other than Anthropic's, it lists the models to pick from; `autono automations check` asks such a server whether it answers and has the model. Only runs on Anthropic's API have a price and a usage limit
- **An app that serves it**: `providers.<name>.app` names an app ([[Guides/Settings|Settings]]) that runs the server on this machine. It's kept open while a routine or hook that's on uses the provider, which is red while it's closed; a run opens it first
- **Apple Intelligence**, on a Mac with Apple silicon and macOS 26 or later: turn it on in System Settings, run `autono setup --provider`, choose Apple Intelligence. It runs through [apfel](https://github.com/Arthur-Ficial/apfel), a third-party server for the model built into macOS. Setup installs it with Homebrew if you agree, adds it as the app `apfel`, and asks you to trust its scripts. Don't start it with `brew services` too: the app keeps it open. The model is small and holds 4096 or 8192 tokens in all (`apfel --model-info` says), so it suits short prompts with few tools. It runs beside Ollama, on port 11535; an `apfel` app whose files you changed yourself stays on the port it had. Experimental and untested
- **What an earlier version set** (`llm.backend`, `llm.api.*` and its key) becomes a provider by itself, disabled if the backend was `none`. Each prompt you had is given every provider as its list, starting with the one it ran on. A usage limit or budget whose provider isn't set up can't be kept: a notification says which, with the command that adds the provider with it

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
