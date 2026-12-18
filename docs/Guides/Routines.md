Back to [[Home]]. See also [[Guides/Writing a routine|Writing a routine]], [[Guides/The menu bar app|The menu bar app]].

A routine goes through the same steps whichever way you add it: **add it**, **try it** with a dry run, **trust it**, **turn it on**. A new routine starts paused and untrusted, so nothing runs for real until you've done the last two.

## Add your own
Write a routine file ([[Guides/Writing a routine|Writing a routine]]), then add it:

```sh
autono automations create digest --from ./digest.prompt
autono automations update digest --from ./digest.prompt   # replace it later; its settings are kept
```

Both validate the file first. A routine is an LLM prompt or a program, an executable with a `automation.yaml`, which you add from its file in a terminal (`autono automations create backup --from ./backup/routine.yaml`): see [[Guides/Writing a program|Writing a program]]. Prompts are kept in `automations/prompts/`, programs in `automations/programs/<name>/`; hooks, which run on events, are kept apart in `hooks/` ([[Guides/Writing a hook|Writing a hook]]), and no two share a name. `autono automations list` shows both kinds; `--kind llm` or `--kind program` only one. You can also edit files in the routines folder directly (`autono paths` shows where), or ask Claude to write one ([[Guides/Using it from Claude|Using it from Claude]]). `autono automations delete <name>` removes a routine with its settings, trust, secrets and memories; its run history stays.

## Add one from a template
Templates are routines (and programs, hooks and streams) shared as files, grouped by tags (general to specific). They come from the repository's `templates/` folder when you or your team add some there, and a release carries whatever that folder holds. The app ships one: `app-events` (macOS and Linux), a stream of the app's own notifications and health changes, so a hook can act when the app tells you something (`autono events` prints the same).

```sh
autono templates list
autono templates install projects/acme/standup --set channel=C0123456789
```

- `--set <param>=<value>` gives a parameter its value (repeatable); a required one you leave out is asked for. `--as <name>` names the routine differently, e.g. to install one template twice with different parameters
- Templates under `projects/<project>/` are for that project's members; the installer asks which projects you work on before offering them
- The template is copied into your routines folder, where it's yours to edit. Parameter values become settings (`routines.<name>.params.<param>`), so you can change them later (see [[Guides/Settings|Settings]])
- `templates list` shows only the ones for your OS; `--all` shows every one
- Programs, hooks and streams can be templates too: `templates list` shows each one's kind. Installing one adds it off and untrusted, as adding it from its files would; one that ships as source is built first, so its toolchain (e.g. `go`, or Xcode's `swiftc`) must be installed. Installing a hook installs the stream it listens to with it when you don't have it. Turn them on with `automations trust <name> --resume` or `automations trust <name> --resume`. A template that can't be read is skipped with a warning saying why, and the others are listed and install as usual
- In the menu bar app: Setup › **Templates**

Check which servers an installed routine uses (`autono automations show <name>`), add any that are missing ([[Guides/Adding a plugin|Adding a plugin]]) and sign in to them ([[Guides/Plugins and sign-ins|Plugins and sign-ins]]).

## Try it
```sh
autono automations check digest     # without calling the model: file, settings, servers connect, allowed tools exist
autono run digest --dry-run      # a real run, except that nothing is posted or written
```

A prompt's dry run calls the model and every read-only tool for real, and intercepts every tool that writes: it prints what each write would have sent, then the routine's final reply; it needs no trust. A program's dry run passes it `--dry-run` when it writes, and needs trusting first: until then neither a run nor a dry run is offered. Dry runs leave no run history. From the menu bar app, **Run Now** › **Dry Run** runs it in the background; its output goes to the daemon's log.

A run by hand can be given something for that run alone with `--extra`, a dry run's too. A prompt gets it as extra instructions after its prompt, which win where they conflict with it; a program gets it as extra arguments after its own, split at spaces (quotes keep spaces in one). The run's record (`autono runs show`) keeps it.
```sh
autono run digest --extra 'Only the #eng channel today'
autono run backup --extra '--only "My Photos"'
```

## Trust it
A routine runs for real only once you've trusted it with what it can reach: for a prompt, its servers, the tools it may call (split into writes and reads), the agent CLI's built-in tools it may use, its plugin sections and its folder; for a program, its executable and file. Trusting it trusts the apps it needs while they aren't trusted, in the same review, which shows their scripts and checksums.

```sh
autono automations trust digest     # shows what it can reach and what changed, then asks
```

In the menu bar app: **Turn On…** (on the routine's screen, beside it in Routines, or from the menu), then **Trust and Turn On**, which also resumes it; Setup's Trust and Turn On does the same. Only you can trust a routine: Claude can't, through the MCP server.

**Trust is taken away** when any of what it can reach changes (a new server, tool, built-in tool, plugin section or folder; a program's executable or file). Its prompt, schedule, model and other settings don't affect it. An untrusted routine isn't scheduled (the dot turns red: "can't be scheduled"), and running it for real is refused, until you trust it again.

## Turn it on
New routines start paused and untrusted. Turning one on is one step: trusting it with what it can reach, and running it on its schedule.

```sh
autono automations trust digest --resume   # shows what it can reach, then one yes trusts it and resumes it
autono automations resume digest           # runs on its schedule (once trusted)
autono automations pause digest            # doesn't; you can still run it by hand
```

In the menu bar app: **Pause** / **Resume** on its screen. A routine without a schedule only runs by hand.

To change when it runs, use the schedule picker on its screen, or set a cron (local time):

```sh
autono schedule describe '20 9 * * 1-5'                       # "At 09:20, Monday through Friday", next times
autono schedule build --days mon,wed,fri --at 08:30           # the cron for those days and time
autono settings set routines.digest.schedule '0 17 * * 5'
```

If your computer was asleep or off at a scheduled time, the run starts when the daemon is back, as long as it's no later than the routine's `staleness`; later than that it's recorded as missed. A Mac waking briefly in the night for maintenance doesn't start runs; they wait until it's properly awake. A run cut off by the computer going to sleep runs again once it's awake, as long as it hadn't changed anything yet.

Most routines redo the same thing each time, so the latest run that works makes earlier failures irrelevant (`each-run: supersedes-previous`, the default). One whose runs each produce something of their own, a day's timesheet say, is `each-run: stands-alone`: every occurrence within its `catch-up-window` (14 days) without a successful run is a gap, whatever kept it from running or working (only time while it's paused, off or not yet turned on has none, and changing its schedule starts afresh), and once its last run works it shows yellow with how many there are. `automations show <name>` lists them, and `automations dismiss <name> <occurrence>` (or `--all`, back to green) counts them as done without running, as a success would. `automations catch-up <name>` runs the 20 oldest in the background, each as of its time, one at a time, oldest first, until all are tried, and one notification says how many were caught up and how many failed (those stay gaps; a failed catch-up doesn't turn it red); `--dry-run` lists the ones it would take, `stop <name>` ends it, and catching up again takes the next 20. Hooks have the same with `automations catch-up`, each gap run again with the event it missed.

To run a routine whose runs stand alone as of times it never had, before it existed or off its schedule, backfill them: `automations backfill <name> --from <day> [--to <day>]` takes its schedule's times on those days, `--at <day>T<time>` a one-off time (a Saturday for a weekdays routine); they're gaps until each succeeds or is dismissed, and they're caught up the same way. A routine covering the previous workday is backfilled with the day after: for a Friday, the following Monday.

## Run it now, stop it
```sh
autono run digest                         # now, in this terminal; prints its reply
autono start digest                       # now, in the background
autono stop digest                        # stops a run in progress or waiting its turn
```

In the menu bar app: **Run Now** and **Stop**. Running by hand ignores the schedule and whether the routine is paused, but needs trust. Runs take turns, one at a time, unless a routine is set to run in parallel; one waiting shows as "Waiting for its turn". A stopped run is recorded as stopped, not failed. A backfill computes `today` and `since` for that day: Monday's date covers Friday.

## Read what it did
```sh
autono runs                                    # recent runs: when, origin, outcome, why
autono runs digest --since 7d
autono runs show digest/2026-11-19T172022Z       # one run: inputs, tool calls, writes, tokens, final text
autono runs show digest/2026-11-19T172022Z --open # as a readable report
```

In the menu bar app: the routine's **Runs** tab. Outcomes are `success`, `failed`, `needs-reauth`, `missed`, `skipped` (over the usage limit) and `stopped`. History is kept for `history.retention-days` (90 by default).

## Memories
Memories are short, lasting rules you give routines, e.g. "Leave out issues labelled wontfix". They're yours only: routines read them, never write them.

```sh
autono memory add "Write dates as YYYY-MM-DD"                          # for every routine
autono memory add "Leave out issues labelled wontfix" --routine digest  # for one routine
autono memory list [--routine digest]
autono memory edit <id> "<new text>"
autono memory rm <id>
autono memory compact [--routine digest]   # merges duplicates and outdated ones, after showing you
```

A routine gets them only where its prompt includes `{{> memories}}`. Each memories file is kept small (`memories.max-chars`); past it, `memory add` asks you to compact first. They're plain Markdown files in the data folder (`memories/_global.md`, `memories/<routine>.md`, one memory per `- ` line), which you can edit by hand. In the menu bar app, a routine window's **Memories** tab shows that routine's own. Programs have none.

Facts that must be applied exactly (e.g. which repository maps to which team) belong in the routine's prompt or parameters, not in memories.
