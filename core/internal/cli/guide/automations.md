# Writing an automation

An automation is an LLM prompt or a program, run on its schedule (a routine), when a stream prints an event (a hook), or by hand. Each is named (lowercase letters, digits, dashes): a prompt is `<name>.prompt` in the app's `automations/prompts/` folder; a program is `automation.yaml` beside its executable in `automations/programs/<name>/` (`%{command} guide programs`). One that runs when a stream prints an event is a hook (`%{command} guide hooks`). This is the prompt: a Dotprompt file, YAML frontmatter, then a Handlebars prompt.

## Example
%{file:new-notes.prompt}

## Rules
- Dotprompt keys: `description`, `tools`, `output` (result schema), `config`
- App keys are dotted (`autonomator.servers:`); an unknown one is an error. Those marked settings can be overridden: `settings set automations.<name>.<key> <value>`
- `autonomator.schedule` runs it on a schedule; left out, it runs only by hand. A prompt on a stream's events is a hook (`%{command} guide hooks`)
- `autonomator.relies-on: [collector, analysis]` (`relies-on` in a program's `automation.yaml`) names the automations whose work this one builds on. While one of them is red, paused or not installed, or has failed and not succeeded since, this one is red too, and doesn't run, by hand or as a dry run either: fix or run the one below first. What's due meanwhile is held, and runs once that's well again: of the times of a schedule only the newest, and the others are gaps if each run counts (`each-run: stands-alone`). It isn't started by their runs, and gets nothing from them: a schedule, and a file both know, do that. Trusting it trusts all that's below it, but turns on only it; `trust <name> --resume-all` turns on all that's below it too. Two can't rely on each other
- `tools` are names its servers offer (`%{command} mcp tools <server>`), and `%{notifyTool}`, the app's own tool, which needs no server (a server's tool of that name is named with its server). `automations create` refuses unknown servers and tools
- A tool two of its servers offer (two accounts of one plugin: `autonomator.servers: [slack, slack-work]`) is named with its server, `server/tool` (`slack-work/slack_search`); an unqualified name offered by both is an error. The model sees `server/tool` as `server__tool`, described as that server's
- `autonomator.fixed` gives a plugin values the model can't change, whatever it reads (Fixed values)
- `{{role "system"}}` starts the instructions, `{{role "user"}}` the request; no one answers questions during a run
- The model ends by calling `%{outcomeTool}` (%{outcomes}), held to the automation's outcome contract (How a run ends); a run that never reports fails. Don't list it in `tools`
- Parameters: `name`, `type` (%{paramTypes}), `description`, optional `default`; used as `{{name}}`
- `{{> memories}}` adds what I asked it to remember (`%{command} memory add "..." --routine <name>`); `%{notifyTool}` notifies me, and with `acknowledge: true` waits for me to acknowledge it (the app stays red until I do): use it for each thing I must act on. At most %{notifyLimit} a run; listing it needs the `notifications` permission

## Fixed values
A plugin that several automations share is often told by each which part of it is theirs. Said in the prompt, that's a request: text the model reads during a run can talk it into another. Fixed, it holds:

```yaml
autonomator.servers: [cogsworth]
autonomator.fixed: {cogsworth: {project: acme}}
tools: [read_plan, write_plan]
```

- `project` is an argument of the plugin's tools. The app sends it with every call, dry runs included and the same on every backend. The model isn't asked for it, only told what it's set to, and a call that gives another value, or an argument the tool doesn't have, is refused and never reaches the plugin
- Each tool it lists of that plugin has to have the argument, and take the value: one that doesn't is an error, not a tool that isn't held. So a plugin meant for this gives the argument to all its tools (`%{command} mcp tools <plugin>` shows them)
- It's part of what's trusted: changing it needs trusting the automation again. That's why it's written out, and a parameter can't fill it (a template that's a folder can: it's filled when it's installed)
- It can't have built-in tools that reach files or commands beside it, as they could get around it (the backends' tables say which)
- It holds that argument and nothing else: what a tool does with its other arguments is up to the plugin, and another plugin it lists isn't held

## How a run ends
Every prompt says what done means and when there's nothing to do; `automations create`, `automations update` and template installs refuse one that doesn't:

```yaml
autonomator.outcome:
  done: My update is posted in today's Polly "Daily Stand-Up" thread.
  nothingToDo: [My update is already in today's thread]  # [] for none
  writes: [slack_send_message]  # optional: done needs a successful call of each
```

- Keep `nothingToDo` to the bare minimum: usually none, at most one. Models writing automations tend to list many, and each is one more way for a failure to pass as a success. A missing thread, an empty search or a read that returns only old items is a failure, not nothing to do
- The app adds a few lines from it at the end of the instructions, and refuses a report that breaks it (the model can correct it): `nothing_to_do` must name one of the cases, `done` needs each of `writes` to have succeeded (a dry run's intercepted call counts). A write whose last call failed fails the run, whatever the report
- Don't restate the contract in the prompt: the app adds it. Remove any rule there that contradicts it ("if the thread isn't there, don't post and say why" turns a failure into a success); at most one line on what's a failure for this automation in particular, when it isn't obvious
- Every call to its tools is kept with the run: arguments, when, and the result (up to %{callCap} KiB a call, %{runCap} KiB a run) or error: `%{command} runs show <id>`. An agent CLI's built-in tools (Read, Bash…) aren't
- A prompt written before contracts were required still runs, reporting only done or failed; `automations check` and `status` warn about it

## Keys
%{table:fields}

## Inputs
%{table:inputs}

## Providers and models
- `autonomator.llmProviders` lists the providers the prompt can run on, in order of preference. Each is a name alone, or its name with a model and an effort, in that provider's own words; left out, they're its defaults: `[claude-code: {model: opus, effort: high}, codex]`
- It runs on the first that's set up and enabled (`%{command} providers list`), and never moves on because one has a problem or is past its limit. With none it can run on, it doesn't run
- Without the key, whoever adds it lists them: `%{command} settings set automations.<name>.llmProviders "claude-code model=opus effort=high, codex"`, which also replaces the file's whole list; `settings reset` brings that back

%{table:providers}

Built-in tools:
%{table:builtins}

## After writing it
1. `%{command} automations create <name> --from <file>` (MCP: `automations_create` with `source`): writes it to `automations/prompts/<name>.prompt`, paused and untrusted
2. `%{command} run <name> --dry-run`: writes intercepted, no trust needed
3. `%{command} automations trust <name> --resume`: turns it on, after the person's review; an agent runs it (with `--yes`) only when they ask
4. `%{command} automations check <name>`; edit with `%{command} automations update <name> --from <file>`; `%{command} start <name>` runs it now in the background
