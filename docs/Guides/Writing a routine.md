Back to [[Home]]. See also [[Guides/Routines|Routines]] (adding, trying, trusting and running one), [[Guides/Writing a program|Writing a program]], [[Guides/Writing a stream|Writing a stream]], [[Guides/Adding a plugin|Adding a plugin]].

A routine whose action is a prompt is a [Dotprompt](https://google.github.io/dotprompt/) file, `routines/<name>/routine.prompt`: YAML frontmatter that says what the routine may use and what sets it off (`autonomator.schedule`, nothing for by hand, or `autonomator.on` for a stream's events: [[Guides/Writing a stream|Writing a stream]]), then the prompt. The reference is in the app, so it matches the version installed:

```sh
autono guide routines
```

It has a working example, every frontmatter key with its type, default and meaning, the inputs, each backend's models and built-in tools, and the steps once it's written. Claude reads the same guide through the app's MCP server ([[Guides/Using it from Claude|Using it from Claude]]). What follows is what the guide leaves out.

## Saying what done means
Every prompt declares what done means and when there's nothing to do; creating or updating one without them is refused:

```yaml
autonomator.outcome:
  done: My update is posted in today's Polly "Daily Stand-Up" thread.
  nothingToDo: [My update is already in today's thread]  # [] for none
  writes: [slack_send_message]  # optional: done needs a successful call of it
```

Keep `nothingToDo` to the bare minimum, usually none or one: each case is one more way for a failure to pass as a success, and a model writing a routine tends to list too many. A missing thread is a failure, not nothing to do. The app adds a few lines from this to the instructions, refuses a report that cites no declared case or claims done before each write in `writes` succeeded, and fails the run if one gets through. A prompt written before this was required still runs, and `routines check` and `doctor` warn about it.

## Writing the prompt
Write it for an agent working alone. Don't restate the contract (the app adds it), and remove any rule that contradicts it: "if the thread isn't there, don't post and say why" turns a failure into a success. End it with what the final reply should hold (e.g. "the message you posted, or why you didn't"): it's what run history shows. A run fails if the routine reports `failed`, never reports, or a write's last attempt failed (a server refused the post), whatever the model says. Every call to its tools is kept with the run, with what it returned: `autono runs show <id>`.

**Partials**: a file `_<name>.prompt` in the routines folder is shared text any routine includes with `{{> name}}`. `{{> memories}}` is the app's: it brings in your [[Guides/Routines#Memories|memories]].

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
With `notify` in `autonomator.servers` and `notify_me` in `tools`, the model can send you a desktop notification: a `title`, a `body`, and `urgent` for something you must see now (it breaks through Focus). Clicking it opens the run (its details and output), or its `url` when it has one (a pull request, a thread). It's a write: dry runs intercept it. With `acknowledge`, it's for something you must act on (each request someone made of you, say): the app shows it with an Acknowledge button, the indicator stays yellow until you acknowledge it (red, while anything else is wrong), and clicking it opens its link, or its run, and acknowledges it (closing it doesn't); `notifications ack <id>` or `notifications ack --all` acknowledges from a terminal.

## Working in a folder
With `autonomator.folder`, a run works in that folder (an absolute path or `~/...`), and its `CLAUDE.md` (`claude-code`) or `AGENTS.md` (`codex`) is added to the instructions; the folder's own agent settings and hooks are never loaded. With `autonomator.builtinTools` the model can read or change files there, e.g. `[Read, Grep, Glob]` (on `codex`: `[shell]`). `autonomator.session: save` keeps the session so you can resume it from that folder (`claude --resume <id>`, `codex resume <id>`). `folder`, `session` and `builtinTools` need an agent CLI backend (`claude-code` or `codex`).

## Thinking
`autonomator.effort` (or the setting `routines.<name>.effort`) says how hard the model thinks. On `claude-code` and `codex` it's the CLI's own effort. On a local model it's sent to the server as `reasoning_effort`: `none` turns thinking off, which makes a simple routine much faster on a thinking model, and `low`, `medium` or `high` set how much it thinks; `xhigh` and `max` aren't for local models, and a run with one fails saying so. `default` leaves it to the model. Anthropic API models take only `default`.
