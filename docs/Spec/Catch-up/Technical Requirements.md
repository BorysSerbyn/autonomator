Back to [[Home]]. See also [[Spec/Catch-up/Functional Requirements|Catch-up Functional Requirements]]. Why: [[Spec/Catch-up/Technical Decisions|Catch-up Technical Decisions]]. The app: [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]].

## Settings
| Field | Default | Meaning |
|---|---|---|
| `each-run` | `supersedes-previous` | `supersedes-previous` or `stands-alone`; in `RunConfig`, so every kind has it (`automator.each-run` in a prompt's or a hook's file, `each-run` in `program.yaml`, `routines.<name>.each-run` / `hooks.<name>.each-run` in settings) |
| `catch-up-window` | `14d` | How far back an occurrence can be a gap; ignored when runs supersede |

## Occurrences in history
- **Every record says its occurrence** (`occurrence`): a routine's scheduled time (its slot, a backfilled time, or the time of a run started by hand) in RFC 3339 and UTC (one written with an offset reads as its instant in UTC), a hook's event as `<watcher>:<event ID>` (a batch's latest)
- **Missed occurrences are each recorded** for a routine whose runs stand alone: the scheduler, catching up after sleep or a stop, writes one missed record per slot it didn't run, back to the catch-up window, at most the latest 1000 (`scheduler.MaxMissed`), together (one run-status write, one check for what turned red). It counts the slots first and then keeps only those, so an every-minute schedule over the window holds at most 1000. Only paused or off time (`enabled` false) has no occurrences. One whose runs supersede keeps one record for the missed ones, as before
- **A hook's events are kept** with its record (the event as given to the hook), so a gap can be run again; an event dropped unrun (past its staleness, gone stale waiting, or too many runs of it waiting) is recorded as missed, with its event, when its runs stand alone (`recordDropped`), unless its occurrence has a record already (a watcher forgets seen events sooner than the window, and may print one again)
- **Catch-up runs** carry `catchUp: true` and their occurrence; **dismissals** are records too (outcome `dismissed`, the occurrence, when), which `runs` leaves out

## Gaps and health
- **`Gaps`** is computed from history, in the core: per occurrence within the window, a success or a `dismissed` closes it for good; every other occurrence recorded is a gap, its latest record giving its outcome and reason. No outcome is treated apart. Listing reads only the records whose file names are within a day of the window, and it keeps the latest 1000 gaps (`runstatus.MaxGaps`), for routines and hooks alike
- **Run status** gains, per routine and hook, `gaps` (the count; shown as "1000+" from 1000) and `oldestGap` (its occurrence and reason); health is `attention` when its last scheduled run is fine and `gaps > 0`, with a reason of kind `gaps` opening its screen. Catch-up records never set `lastRun`
- **Rows** (`list`, `show`) carry `eachRun`, `catchUpWindow` and `gaps`; `show` lists the gaps (occurrence, outcome, reason, the run's ID)
- **Actions**: `catch-up` while it has gaps and `dismiss` on a gap, from the core's action table; remote rows get them when `serve` allows `catch-up` and `dismiss`

## Catch-up
- **`routines catch-up <name> [--dry-run] [--json]`**, **`hooks catch-up <name> …`**: takes the 20 oldest gaps; `--dry-run` lists them (and how many are left beyond them)
- **`routines backfill <name> [--from <day> [--to <day>]] [--at <time>…] [--dry-run] [--json]`**: the same command (`catchUpCmd`) with another selection (`engine.Backfill`): its schedule's slots on those days (at most 1000, else refused; `scheduler.Slots` stops at the 1001st) and each `--at` time, none in the future, less those a success or dismissal closed (`history.Open`), each as its gap or, with no record, `missed` "never run"; the 20 oldest of them. Nothing is recorded for them until they run. Not refused when its runs supersede; refused without a schedule unless only `--at` is given
- **Detached**: it starts a background process (as `start` does: `catch-up <name> --here`, logging to `start.log`) that holds `locks/catch-up-<name>.lock` (waiting for it if it's held, as for an instant while something checks whether it's catching up) and runs them in batches of 5 (`engine.CatchUp`): a batch's runs start together and take their turns as any run does (queue, no overlap, trust), and the next batch starts once they've all ended. A routine's gap runs with trigger `backfill` at its occurrence's time (its today, since and now as of it); a hook's with trigger `event` and the events its record kept. The command answers once it has started, with the gaps it took (`CatchUpOutput`: `gaps`, `left`, and `warning` when usage is over the limit, which doesn't hold it back)
- **Run status** shows it per routine and hook (`catchingUp`: `startedAt`, `done`, `failed`, `left`), and so do rows; the scheduler drops one whose process is gone (its lock isn't held), but not one that started after it looked
- **`stop <name>`** ends it while it runs, when no other run of it is in progress: it writes the catch-up's own request (`locks/catch-up-<name>.stop`), which only the catch-up watches; its runs in progress end as `stopped` and stay gaps, the rest aren't run. Its runs don't watch the routine's stop request, which stays for its other runs
- **Refused** before it starts when its runs supersede, while a catch-up of it runs, and while it isn't trusted or ready (its readiness problems, besides its watcher's: the events are kept), as a run is
- **The end**: one notification of the app's own (system, kind `app`), "<name>: Caught up N of M; K failed again", its body how many gaps are left; it has `gaps` true, so opening it (`notifications open`) answers `show-run` for it with `gaps` true: its screen on its gaps
- **`routines dismiss <name> <occurrence>|--all`**, **`hooks dismiss …`**: records dismissals
- **`serve`** allows `routines|hooks catch-up`, `routines backfill` and `dismiss` (not read-only)

## Contracts and tests
- **Contracts**: the new fields on rows and run status, `catch-up`'s and `dismiss`'s answers, the action names
- **Tests**: each missed occurrence recorded only when runs stand alone; a later success leaving gaps (yellow) or not (green) by the setting; paused occurrences not gaps; the window; a run by hand as of an occurrence closing it; dismiss one and all; catch-up's 20 and 5, a failure not stopping the rest, a backfill's selection and its bound, the notification, `stop`; a failed catch-up run not turning it red; a hook's event replayed as kept
