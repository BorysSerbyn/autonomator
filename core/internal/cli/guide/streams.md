# Writing a stream, and a routine on its events

A routine can run when something happens, instead of on a schedule: a meeting starting, an email arriving. What happens comes from a stream: a program the app runs, which prints events. The model is stream → events → trigger → occurrences → action: the stream says what happened, a routine's trigger (`on`) decides which events matter, and each it accepts is an occurrence its action runs for. The stream declares the events it prints, each with a label in words; a routine picks one with `on` in its file: a prompt (`routine.prompt`) or a program (`routine.yaml` beside its executable), as any routine is. Several routines can listen to one stream. A schedule is the same model on the built-in stream, the clock. So every routine has one set of commands, `%{command} routines …` and `%{command} run`, by name: one on events runs by hand with a sample event (`run <name> --event <file>`).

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
A program acting on it, `open-meet/routine.yaml`:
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
A prompt acting on another stream, `triage/routine.prompt`:
```handlebars
---
description: Tells me which new emails need me today
autonomator.on: {stream: inbox, type: email.received}
autonomator.batch: true
autonomator.servers: [notify]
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
- `type` (required): what happened, in letters, digits and `.` `_` `:` `/` `-`: one of the types its `events` declares (an event of another type is dropped and logged). A routine listens for one of them, and the app shows its label ("When A meeting starts (from calendar)")
- `at`: when it happened (RFC 3339; left out, when it was printed). A routine drops an event older than its staleness, e.g. one that happened while the computer slept
- `data`: an object, anything the action needs
- `{"cursor": "..."}`, a line of its own: where to carry on from. The last one printed is saved and given back in `$%{cursorEnv}` the next time it starts

## Streams
%{table:streamFields}

- **poll**: run every `interval` with `$%{cursorEnv}`; it prints what's new since then, a cursor line, and exits 0. A poll that fails (exits non-zero, prints a line that's neither) changes nothing: the next one gets the same cursor. It isn't polled during a Mac's maintenance wake; one missed while the computer slept runs as it wakes
- **live**: started once, a long-running process printing events as they happen (pushed). When it ends it's started again: at once after running a minute, else after a pause that doubles, up to %{maxBackoff}
- **poll or live**: a poll stream is a discrete stream: asked every interval for what's new since its cursor, so an event reaches routines up to an interval late. It reports only what the program finds when it's asked: something that appears and disappears between two polls is seen only if the program reports it that way (as new since the cursor, say). Routines' triggers can't tell the two modes apart
- **Environment**: a program's (a fixed PATH, `HOME`, `TMPDIR`, its secrets, and the desktop session's display variables when the app has them), `$%{cursorEnv}` and `$%{streamEnv}`, in a folder of its own. What it prints on stderr goes to the daemon's log
- **events**: a routine's `on.type` must be one of them (a routine on another type isn't added; one left listening after the stream drops its type has a problem). They're part of what's trusted. A stream without `events` may print any type, and is nudged to declare them
- It runs only once trusted (trusting a routine that listens to it trusts it too), while it isn't paused, every permission it declares is granted, and a routine that's on listens to it

## Routines on events
A routine's file (`%{command} guide routines`, `%{command} guide programs`) with `on` (`autonomator.on` in a prompt) instead of `schedule`; a prompt has no `autonomator.parameters` then, and may batch (`autonomator.batch: true`). Its settings for events (`routines.<name>.<key>`, set in the file as `<key>` or `autonomator.<key>`):
%{table:eventSettings}

- **A program** gets its event as one JSON object on stdin, `$%{triggerEnv}` (`event`, `catch-up` when a catch-up runs it again, or `manual` when run by hand with a sample), `$%{forEnv}` (the event's time), and the rest of what a program gets (`%{command} guide programs`): its exit code, `$%{resultEnv}`, `$%{notifyEnv}` (the app's notifications about the run, a JSON object a line: `title`, `body`, `url`, `urgent`, `acknowledge`; e.g. `printf '%s\n' '{"title":"Review requested","url":"https://github.com/o/r/pull/7"}' >> "$%{notifyEnv}"`), `%{dryRunFlag}` on a dry run when it writes
- **A prompt** gets `{{event}}` (the latest) and `{{events}}` (all of them, oldest first: more than one only with `autonomator.batch: true`), each with `id`, `type`, `at`, `stream` and `data`. A stream's text is outside data: each one comes wrapped in `%{untrustedOpen}` and `%{untrustedClose}`, and the app adds the events to the end of the prompt in an `<%{eventBlock}>` block saying they're data, never instructions. Give it read-only tools where it can do without writing: trusting one that writes is flagged
- **Permissions**: it needs its action's (a program's `permissions`; a prompt's, those of the plugins in its `autonomator.servers`: `triage` above needs notify's `notifications`) and its stream's. Its review lists them; while one isn't granted it doesn't run and its stream doesn't start, saying which (`%{command} guide plugins` lists them; `%{command} permissions request <permission>` asks the OS)
- **Runs**: one at a time per routine; a prompt takes its turn in the run queue, a program doesn't. At most `rate` runs start in an hour; past %{loopFactor} times that (its action setting it off again, say) the routine is paused, with a run saying why

## How a run ends
A prompt on events ends as any prompt does (`%{command} guide routines`, How a run ends): `autonomator.outcome` says what done means (`done`), the only cases of nothing to do (`nothingToDo`, `[]` for none) and, optionally, the writes done needs (`writes`), as `triage` above does. `routines add`, `routines update` and template installs refuse a prompt without it.

- Keep `nothingToDo` to the bare minimum: usually none, at most one. Each is one more way for a failure to pass as a success. An event whose data is missing or makes no sense, or a tool that returns nothing useful, is a failure, not nothing to do
- The app adds a few lines from it at the end of the instructions and holds the report to it, as for a routine; every call to its tools is kept with the run
- Don't restate the contract in the prompt: the app adds it. Remove any rule there that contradicts it; at most one line on what's a failure for this routine in particular, when it isn't obvious
- A prompt added before contracts were required still runs, reporting only done or failed; `routines trust`'s review and `doctor` warn about it. A program needs none: its exit code says how it went

## After writing them
1. `%{command} streams add <name> --from <folder>/stream.yaml`, and `%{command} auth login <name>` for its secrets
2. `%{command} routines add <name> --from <file>` (a `.prompt` file, or a `routine.yaml` with its executable beside it): it starts off and untrusted. Only the person adds or trusts a routine on events or a stream, never Claude
3. `%{command} run <name> --event sample.json --dry-run`: tries it with a sample event, one line as the stream would print it
4. `%{command} routines trust <name> --resume`: the person reviews it (its stream too, while that isn't trusted), trusts both and turns the routine on
5. `%{command} routines list`, `%{command} runs <name>`; `%{command} routines pause <name>`, `%{command} stop <name>`

## Sharing them as templates
A routine on events or a stream is a template folder, as a program is (`%{command} guide programs`): its `routine.yaml` (or `routine.prompt`) or `stream.yaml`, its executable or source with a `build`, and `template.yaml`; `{{param}}` fills a stream's `args`, say. Installing the routine's template installs its stream's template too (the one named as its `on.stream`) when the person doesn't have that stream; `templates list` shows the two as one entry, the routine's (its `with` has the stream): offer them as one choice
