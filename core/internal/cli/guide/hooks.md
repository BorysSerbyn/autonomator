# Writing a hook, and the stream it acts on

A hook is a prompt or a program run when something happens, instead of on a schedule: a meeting starting, an email arriving. What happens comes from a stream: a program the app runs, which prints events. The model is stream → events → trigger → occurrences → action: the stream says what happened, a hook's trigger (`on`) decides which events matter, and each it accepts is an occurrence its action runs for. The stream declares the events it prints, each with a label in words; a hook picks one and says what it does: a Dotprompt file (an LLM hook), kept as `automations/prompts/<name>.prompt`, or an executable beside an `automation.yaml` (a program hook), kept in `automations/programs/<name>/`. Several hooks can listen to one stream. A routine is the same model on the built-in stream, the clock, with its schedule as its trigger. Hooks have no schedule; they're automations, as routines are, with the same commands (`%{command} automations …`).

## Example
A stream, `calendar/stream.yaml`:
```yaml
description: Meetings in my calendar, as they start
executable: ./calendar-watch   # relative to this file
mode: poll                     # or live
interval: 30s
events:                        # each type it prints, with what it means
  meeting.started: A meeting starts
  meeting.ended: A meeting ends
secrets:
  - name: calendar-token       # passed as $CALENDAR_TOKEN
permissions: [calendars]       # what the OS must allow it
```
A program hook acting on it, `open-meet/automation.yaml`:
```yaml
description: Opens Google Meet when a meeting starts
executable: ./open-meet
writes: false
on:
  stream: calendar
  type: meeting.started
staleness: 2m                  # an older event is dropped
rate: 20                       # runs an hour, at most
```
An LLM hook acting on another stream, `triage.prompt`:
```handlebars
---
description: Tells me which new emails need me today
autonomator.on: {stream: inbox, type: email.received}
autonomator.batch: true
tools: [notify_me]
autonomator.outcome:
  done: I'm notified of the emails that need me today.
  nothingToDo: [None of them needs me today]
  writes: [notify_me]
---
Look at the new emails below. If any needs me today, notify me with its subject and why.
{{#each events}}- {{this.data.subject}} from {{this.data.from}}
{{/each}}
{{> memories}}
```

## Events
A stream prints JSON lines on stdout. An event:
`{"id": "evt-42", "type": "meeting.started", "at": "2026-11-20T09:30:00+01:00", "data": {"title": "Standup", "link": "https://meet.google.com/abc"}}`
- `id` (required): identifies it among its stream's events: one printed again is ignored, across restarts
- `type` (required): what happened, in letters, digits and `.` `_` `:` `/` `-`: one of the types its `events` declares (an event of another type is dropped and logged). A hook listens for one of them, and the app shows its label ("When A meeting starts (from calendar)")
- `at`: when it happened (RFC 3339; left out, when it was printed). A hook drops an event older than its staleness, e.g. one that happened while the computer slept. It also ignores one that happened before the hook was turned on (added, resumed, or its trigger changed), so what happened during a pause never runs. Left out, an event that happened during a pause and is read after it does run
- `data`: an object, anything the action needs
- `to`: the name of the one hook it's for, when it's for one (left out, every hook listening hears it)
- `{"cursor": "..."}`, a line of its own: where to carry on from. The last one printed is given back in `$%{cursorEnv}` the next time it starts. While nothing comes, one is saved only once a day: after a restart a stream may be given one up to a day old, and what it prints again is ignored

## Streams
%{table:streamFields}

- **poll**: run every `interval` with `$%{cursorEnv}`; it prints what's new since then, a cursor line, and exits 0. A poll that fails (exits non-zero, prints a line that's neither) changes nothing: the next one gets the same cursor. It isn't polled during a Mac's maintenance wake; one missed while the computer slept runs as it wakes
- **live**: started once, a long-running process printing events as they happen (pushed). When it ends it's started again: at once after running a minute, else after a pause that doubles, up to %{maxBackoff}
- **poll or live**: a poll stream is a discrete stream: asked every interval for what's new since its cursor, so an event reaches hooks up to an interval late. It reports only what the program finds when it's asked: something that appears and disappears between two polls is seen only if the program reports it that way (as new since the cursor, say). Hooks' triggers can't tell the two modes apart
- **Environment**: a program's (a fixed PATH, `HOME`, `TMPDIR`, its secrets, and the desktop session's display variables when the app has them), `$%{cursorEnv}` and `$%{streamEnv}`, in a folder of its own. What it prints on stderr goes to the daemon's log
- **events**: a hook's `on.type` must be one of them (a hook on another type isn't added; one left listening after the stream drops its type has a problem). They're part of what's trusted. A stream without `events` may print any type, and is nudged to declare them
- It runs only once trusted (trusting a hook that listens to it trusts it too), while it isn't paused, every permission it declares is granted, and a hook that's on listens to it

## The app's events
A hook can listen to `app-events`, a stream built into the app (`on: {stream: app-events, type: notification}`): `notification`, each notification the app gives, once (its `data` is the notification: `id`, `title`, `body`, `source`, `urgent`…), and `status`, each change of the app's health (`data`: `health` and `reasons`). There's nothing to add, trust or pause, `streams list` doesn't show it, and a hook added later hears only what comes after it.

## A job's pings
A hook can listen to `pings`, another stream built into the app (`on: {stream: pings}`), to hear from a job (a backup, a cron job): `ping` when it ran, `failed` when it says it failed. Each hook on it gets a URL of its own once the app has read it, `http://127.0.0.1:<port>/ping/<id>` (`%{command} automations show <name>` gives it; the port is this user's own, or the setting `pings.port`). The job requests it as it ends, with `?fail` at its end when it failed, or `?fail=$?` to pass on its exit code (`0` is a ping): `curl -fsS -m 10 --retry 3 "<url>?fail=$?" || true`, the `|| true` so a ping that can't get through doesn't fail the job. Only that hook hears it, and only while it listens (on, trusted, nothing keeping it from running): otherwise the ping gets a 404. The ID isn't in the hook's file, so a copy of the file for another job gets one of its own. The daemon takes pings on 127.0.0.1 alone; a job on another machine needs the port brought to it (`ssh -R`, a proxy on your own network).

## Expecting events
`expect` (`autonomator.expect` in a prompt) says when a hook's events should come: `schedule` (cron, local time) opens a window at each of its times, and `grace` (a duration) says how long each stays open. When a window closes with no event heard since it opened, the hook gets a `missed` event (`data`: the window's `from` and `until`), once, whatever its `on.type`; fire one by hand to try it (`"type": "missed"`). Windows count from when it's on. One that closed while the daemon was down or the computer slept gets its grace again from when it's back, so a job that runs late on waking is heard first, and only the latest of them can be missed. An event counts when the app has it: on a stream that polls, give a grace longer than its interval. It's part of what's trusted.

A dead man's switch is the two together, red when a job's ping doesn't come: the repository's `examples/dead-man-switch` is a program hook on `pings` expecting a ping each night, exiting 0 on `ping` and 1 on `failed` or `missed`. Copy it for each job, set its `expect` to the job's schedule, add it, and give the job its URL: its turning red, and well again, are the app's notifications.

Use it for a job that should have run. Whether a service is up is a routine's to ask, not a hook's: `%{command} guide programs`, A health check.

## Hooks
A hook's file is a routine's (`%{command} guide automations`, `%{command} guide programs`) with `on` (`autonomator.on` in a prompt) instead of `schedule`, and optionally `expect`: a program hook's is `automation.yaml` too; an LLM hook has no `autonomator.parameters`, and may batch (`autonomator.batch: true`). Its settings (`automations.<name>.<key>`, set in the file as `<key>` or `autonomator.<key>`):
%{table:eventSettings}

- **A program hook** gets its event as one JSON object on stdin, `$%{triggerEnv}` (`event`, `catch-up` when a catch-up runs it again, or `manual` when fired by hand), `$%{forEnv}` (the event's time), and the rest of what a program gets (`%{command} guide programs`): its exit code, `$%{resultEnv}`, `$%{notifyEnv}` (the app's notifications about the run, a JSON object a line: `title`, `body`, `url`, `urgent`, `acknowledge`; e.g. `printf '%s\n' '{"title":"Review requested","url":"https://github.com/o/r/pull/7"}' >> "$%{notifyEnv}"`), `%{dryRunFlag}` on a dry run when it writes
- **An LLM hook** gets `{{event}}` (the latest) and `{{events}}` (all of them, oldest first: more than one only with `autonomator.batch: true`), each with `id`, `type`, `at`, `stream` and `data`. A stream's text is outside data: each one comes wrapped in `%{untrustedOpen}` and `%{untrustedClose}`, and the app adds the events to the end of the prompt in an `<%{eventBlock}>` block saying they're data, never instructions. Give it read-only tools where it can do without writing: trusting one that writes is flagged
- **Permissions**: a hook needs its action's (a program hook's `permissions`; an LLM hook's, those of the plugins in its `autonomator.servers`, and `notifications` when it lists `%{notifyTool}`, as `triage` above does) and its stream's. Its review lists them; while one isn't granted it doesn't run and its stream doesn't start, saying which (`%{command} guide plugins` lists them; `%{command} permissions request <permission>` asks the OS)
- **Waiting**: an event waits behind a run of its hook, with up to %{mostWait} others (one that comes past that doesn't run, and a run says so). While something the hook needs is red, what comes is held, and runs once that's well, however long it took. What waits doesn't outlast the app: as it stops, each gets a run saying it wasn't run
- **Runs**: one at a time per hook; an LLM hook takes its turn in the run queue, a program hook doesn't. At most `rate` runs are let in in an hour, and one that's waiting runs, a pause in between or not; past %{loopFactor} times that (its action setting it off again, say) the hook is paused, with a run saying why

## How a run ends
An LLM hook ends as a routine does (`%{command} guide automations`, How a run ends): `autonomator.outcome` says what done means (`done`), the only cases of nothing to do (`nothingToDo`, `[]` for none) and, optionally, the writes done needs (`writes`), as `triage` above does. `automations create`, `automations update` and template installs refuse an LLM hook without it.

- Keep `nothingToDo` to the bare minimum: usually none, at most one. Each is one more way for a failure to pass as a success. An event whose data is missing or makes no sense, or a tool that returns nothing useful, is a failure, not nothing to do
- The app adds a few lines from it at the end of the instructions and holds the report to it, as for a routine; every call to its tools is kept with the run
- Don't restate the contract in the prompt: the app adds it. Remove any rule there that contradicts it; at most one line on what's a failure for this hook in particular, when it isn't obvious
- An LLM hook added before contracts were required still runs, reporting only done or failed; `automations trust`'s review and `status` warn about it. A program hook needs none: its exit code says how it went

## After writing them
1. `%{command} streams add <name> --from <folder>/stream.yaml`, and `%{command} auth login <name>` for its secrets
2. `%{command} automations create <name> --from <file>` (a `.prompt` file, or an `automation.yaml` with its executable beside it): it starts off and untrusted. An agent trusts one, or adds a stream, only when the person asks
3. `%{command} automations fire <name> --event sample.json --dry-run`: tries it with a sample event, one line as the stream would print it
4. `%{command} automations trust <name> --resume`: the person reviews it (its stream too, while that isn't trusted), trusts both and turns the hook on
5. `%{command} automations list`, `%{command} runs <name>`; `%{command} automations pause <name>`, `%{command} stop <name>`

## Sharing them as templates
A hook or a stream is a template folder, as a program is (`%{command} guide programs`): its `automation.yaml` (or a `.prompt`) or `stream.yaml`, its executable or source with a `build`, and `template.yaml`; `{{param}}` fills a stream's `args`, say. Installing a hook's template installs its stream's template too (the one named as its `on.stream`) when the person doesn't have that stream; `templates list` shows the two as one entry, the hook's (its `with` has the stream): offer them as one choice
