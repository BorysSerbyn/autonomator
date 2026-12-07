Back to [[Home]]. See also [[Spec/Catch-up/Functional Requirements|Catch-up Functional Requirements]]. Why: [[Spec/Catch-up/Technical Decisions|Catch-up Technical Decisions]]. The app: [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]].

## Settings
| Field | Default | Meaning |
|---|---|---|
| `run-outcome` | `supersedes-previous` | `supersedes-previous` or `separate-from-others`; in `RunConfig`, so every kind has it (`automator.run-outcome` in a prompt's or a hook's file, `run-outcome` in `program.yaml`, `routines.<name>.run-outcome` / `hooks.<name>.run-outcome` in settings) |
| `catch-up-window` | `14d` | How far back an occurrence can be a gap; ignored when runs supersede |

## Occurrences in history
- **Every record says its occurrence** (`occurrence`): a routine's scheduled time (its slot, or the time of a run started by hand), a hook's event ID. A run started by hand as of a time has that time as its occurrence
- **Missed occurrences are each recorded** for a routine whose runs are separate: the scheduler, catching up after sleep or a stop, writes one missed record per occurrence past its staleness, back to the catch-up window. One whose runs supersede keeps one record for the missed ones, as before
- **A hook's events are kept** with its record (the event as given to the hook), so a gap can be run again; an event dropped as stale is recorded as missed, with its event
- **Catch-up runs** carry `catchUp: true` and their occurrence; **dismissals** are records too (outcome `dismissed`, the occurrence, when)

## Gaps and health
- **`Gaps`** is computed from history, in the core: per occurrence within the window, its latest record decides (success or `dismissed` closes it); paused or off time has no occurrences, stopped runs aren't gaps
- **Run status** gains, per routine and hook, `gaps` (the count) and `oldestGap` (its occurrence and reason); health is `attention` when its last scheduled run is fine and `gaps > 0`, with a reason of kind `gaps` opening its screen. Catch-up records never set `lastRun`
- **Rows** (`list`, `show`) carry `runOutcome`, `catchUpWindow` and `gaps`; `show` lists the gaps (occurrence, outcome, reason, the run's ID)
- **Actions**: `catch-up` while it has gaps and `dismiss` on a gap, from the core's action table; remote rows get them when `serve` allows `catch-up` and `dismiss`

## Catch-up
- **`routines catch-up <name> [--dry-run] [--json]`**, **`hooks catch-up <name> …`**: takes the 20 oldest gaps; `--dry-run` lists them (and how many are left beyond them)
- **Detached**: it starts a background process (as `start` does) that runs them in batches of 5, each run through the usual path (queue, no overlap, trust, readiness) with the occurrence as its time; the command answers once it has started, with the gaps it took. Run status shows it (`catchingUp`: done, failed, left), and `stop` ends it
- **Untrusted or not ready**: refused before it starts, as a run is
- **The end**: one notification of the app's own (system), "Caught up N of M; K failed again", opening its screen
- **`routines dismiss <name> <occurrence>|--all`**, **`hooks dismiss …`**: records dismissals
- **`serve`** allows `catch-up` and `dismiss` (not read-only)

## Contracts and tests
- **Contracts**: the new fields on rows and run status, `catch-up`'s and `dismiss`'s answers, the action names
- **Tests**: each missed occurrence recorded only when runs are separate; a later success leaving gaps (yellow) or not (green) by the setting; paused and stopped occurrences not gaps; the window; a run by hand as of an occurrence closing it; dismiss one and all; catch-up's 20 and 5, a failure not stopping the rest, the notification, `stop`; a failed catch-up run not turning it red; a hook's event replayed as kept
