Back to [[Home]]. See also [[Guides/Routines|Routines]] (adding, trying, trusting and running one), [[Guides/Adding a plugin|Adding a plugin]].

A routine is a [Dotprompt](https://google.github.io/dotprompt/) file, kept as `automations/prompts/<name>.prompt`: YAML frontmatter that says what the routine may use and when it runs, then the prompt. The reference is in the app, so it matches the version installed:

```sh
autono guide automations
```

It has a working example, every frontmatter key with its type, default and meaning, the inputs, each backend's models and built-in tools, and the steps once it's written. Claude reads the same guide through the app's MCP server ([[Guides/Using it from Claude|Using it from Claude]]). What follows is what the guide leaves out.

## Saying what done means
Every routine declares what done means and when there's nothing to do; creating or updating one without them is refused:

```yaml
autonomator.outcome:
  done: My update is posted in today's Polly "Daily Stand-Up" thread.
  nothingToDo: [My update is already in today's thread]  # [] for none
  writes: [slack_send_message]  # optional: done needs a successful call of it
```

Keep `nothingToDo` to the bare minimum, usually none or one: each case is one more way for a failure to pass as a success, and a model writing a routine tends to list too many. A missing thread is a failure, not nothing to do. The app adds a few lines from this to the instructions, refuses a report that cites no declared case or claims done before each write in `writes` succeeded, and fails the run if one gets through. A routine written before this was required still runs, and `automations check` and `status --check` warn about it.

## Writing the prompt
Write it for an agent working alone. Don't restate the contract (the app adds it), and remove any rule that contradicts it: "if the thread isn't there, don't post and say why" turns a failure into a success. End it with what the final reply should hold (e.g. "the message you posted, or why you didn't"): it's what run history shows. A run fails if the routine reports `failed`, never reports, or a write's last attempt failed (a server refused the post), whatever the model says. Every call to its tools is kept with the run, with what it returned: `autono runs show <id>`.

**Partials**: a file `_<name>.prompt` in `automations/prompts/` is shared text any routine includes with `{{> name}}`. `{{> memories}}` is the app's: it brings in your [[Guides/Routines#Memories|memories]].

## Structured output
For a result in a fixed shape instead of prose, declare it with Dotprompt's `output` (Picoschema):

```yaml
output:
  schema:
    posted: boolean, whether it posted
    message?: string, the message it posted
    reason?: string, why it didn't
```

The run fails if the result doesn't match; a valid one is stored with the run and counts as done.

## Notifying you
With `notify_me` in `tools`, the model can send you a desktop notification (it's the app's own tool, so no server in `autonomator.servers` gives it, and a routine listing it needs the Notifications permission): a `title`, a `body`, and `urgent` for something you must see now (it breaks through Focus). Clicking it opens the run (its details and output), or its `url` when it has one (a pull request, a thread). It's a write: dry runs intercept it. With `acknowledge`, it's for something you must act on (each request someone made of you, say): the app shows it with an Acknowledge button, the indicator stays yellow until you acknowledge it (red, while anything else is wrong), and clicking it opens its link, or its run, and acknowledges it (closing it doesn't); `notifications ack <id>` or `notifications ack --all` acknowledges from a terminal.

## Working in a folder
With `autonomator.folder`, a run works in that folder (an absolute path or `~/...`), and its `CLAUDE.md` (`claude-code`) or `AGENTS.md` (`codex`) is added to the instructions; the folder's own agent settings and hooks are never loaded. With `autonomator.builtinTools` the model can read or change files there, e.g. `[Read, Grep, Glob]` (on `codex`: `[shell]`). `autonomator.session: save` keeps the session so you can resume it from that folder (`claude --resume <id>`, `codex resume <id>`). `folder`, `session` and `builtinTools` need an agent CLI backend (`claude-code` or `codex`).

## Providers and models
`autonomator.llmProviders` lists the [[Guides/Plugins and sign-ins#Providers|providers]] the prompt can run on, in order of preference, each with a model and an effort if it needs its own:

```yaml
autonomator:
  llmProviders: [claude-code: {model: sonnet, effort: high}, codex]
```

It runs on the first that's set up and enabled, and stays on it: it never moves to the next because that one has a problem or is past its limit. When none is, it's red and doesn't run.

**The model** is best a family (`haiku`, `sonnet`, `luna`): it's the newest of that family the provider offers, so a new release needs no change. An exact name, or a server's own alias for one, keeps to that one. History says which model a run used. On `codex`, only an exact name works; without a model, it's the one Codex recommends.

`automations.<name>.llmProviders` replaces the whole list without editing the file, and `settings reset` brings the file's back (`autono automations provider` changes one entry of it at a time):

```sh
autono settings set automations.digest.llmProviders "claude-code model=opus effort=high, codex"
```

## Thinking
A provider's `effort` in the list says how hard the model thinks. On `claude-code` and `codex` it's the CLI's own effort. On a local model it's sent to the server as `reasoning_effort`: `none` turns thinking off, which makes a simple routine much faster on a thinking model, and `low`, `medium` or `high` set how much it thinks; `xhigh` and `max` aren't for local models, and a run with one fails saying so. `default` leaves it to the model. Anthropic API models take only `default`.
