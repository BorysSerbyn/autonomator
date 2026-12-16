Back to [[Home]]. See also: [[Plans/Problems|Plan: problems]].

# Plan: a minimal hook

What a hook is today bundles two things: what runs and when, and everything an installed thing carries. I want a minimal hook that a gatherer can be, with the automation implementing it and more. It's phase 4d of [[Plans/Problems|the problems plan]], on its branch, right after 4c: the stopgaps that plan's gatherers needed (installations re-read every pass, permissions polled, gatherers recording their own errors, "a gatherer isn't a hook" in the daemon's wiring) exist only there, so they go before it merges.

## What a hook is today

`engine.Hook` is three parts with 27 methods on top:
- **`hooks.Hook`, the file:**
  - name, folder and path, and description;
  - `On` (a stream) or a schedule, and `Batch`;
  - a prompt or a program;
  - the raw `File`, and `Source`;
  - `Stored`: the settings section, data folder and secret prefix.
- **`trigger`, a schedule or a stream (15 methods).** A few are about when: `events`, `stream`, `config`. The rest are about being installed: trust approval, turn-on steps, write warnings, gaps (`recall`), `standing`, `describe`.
- **`action`, a prompt or a program (16 methods).** A few are about running: `run`, `stopGrace`. The rest are about being installed: `approval`, `secrets`, settings `config`, `memories`, `describe`, `inspect`, `undeclaredOutcome`.

So the bloat isn't only in `Hook`: its trigger and its action each mix "what runs, and when" with "what an installed thing carries".

## The design

**A hook is a trigger, an action and its run history:**

```go
type Hook struct {
    Trigger Trigger  // when: a stream, with its parameters (the clock is a stream too)
    Action  Action   // what it does
    Runs    []Run    // its run history, written by the dispatcher as each run ends
}
```

- **A hook is never a node; a node can own hooks.** A node is something in the graph that can be broken and depended on; a hook is how something runs. A node that owns a hook judges its run history as part of its own state:
  - an automation is an installation, which is the node, and it has a hook: its `Problems()` reads the hook's runs (failed, stuck, gaps);
  - the app node owns the gatherers: its `Problems()` gives "can't check X", `attention`, for each gatherer whose last run failed. Gatherers aren't nodes, and nothing sits under the app for them.
- **Struct or interface: open.** If the dispatcher writes the run history onto the hook, a struct may be all a hook needs, with the variety in `Trigger` and `Action`. The vetting answers it.
- **The dispatcher gives every hook the same things:** one clock and one dispatcher, and the run history it writes onto the hook (outcome, error, duration).
- **`Trigger` is only the when:** a stream and its parameters. A schedule is the clock's stream.
- **A plain hook's runs supersede each other.** A run that works makes earlier failures irrelevant, so a plain hook has no gaps and no catch-up. Treating each run as standing alone (gaps, catch-up) is part of the automation.

**An automation is a hook, and more.** Everything about being installed is the automation's:
- the file, folder, source, description and settings section;
- trust and approval, secrets and settings values;
- the prompt or the program, the two kinds of action it can have;
- dependencies (its `Below`);
- turn-on steps, write warnings, review, `describe` and `inspect`;
- memories and declared outcomes;
- each run standing alone (gaps and catch-up), and batching.

**A gatherer is a plain hook.** Its action is Go code shipped with the app, so:
- it's trusted as part of the app and needs no approval;
- it has no dependencies: as Go code, it handles what it needs in Go;
- its runs always supersede each other: a missed check simply runs next time;
- it doesn't batch.

**What this unifies.**
- **A failing gatherer is a failing hook.** A gatherer that couldn't ask is just a hook whose last run failed, and the app node, which owns it, says "can't check X". A gatherer's own error recording, and its node, go.
- **Gatherers can listen to streams,** not only run on a schedule:
  - The installations gatherer on a stream watching the hooks folder replaces commands telling the daemon a definition changed, and catches edits made outside the CLI too.
  - A permissions gatherer could listen for the OS's permission changes instead of checking every minute.

**Remotes publish; nothing gathers them.** A remote runs its own gatherers, keeps its own state and judges its own tree; all it publishes is what goes through the protocol: its verdict and the problems its walk found. Locally, a remote's node holds only its connection (reachable, or the session's error) and what the remote published. The session is a stream (the remote's events, with `remoteKeeper` as its source), and a plain hook on it writes each event onto the remote's node. So remotes need no gatherer of their own kind.

## How the trigger's methods divide

A first reading of `trigger.go`; the phase starts by vetting it thoroughly against the code, and reports before building on it.

**A schedule is already a stream:** `onSchedule.stream()` returns `theClock{}`, an `eventStream`. So the minimal trigger may need no schedule-or-stream choice: every hook listens to a stream, with parameters, and the clock is the stream whose events are a schedule's ticks.

| Belongs to | Methods |
|---|---|
| **The hook:** when, and what it hears | `stream()`; `events(occ)`; the `occurrence.Trigger` value `config` returns (schedule, staleness, rate, batch), while reading it from settings is the automation's; the scheduling half of `standing()` (next run, what it hears) |
| **The automation:** being installed | `approval()`, `writeWarning()`, `problems()` (its file's `on.type` against its stream), `dependencies()`, `recall()` (gaps and catch-up), `sample()` (`fire` with a sample event), `turnOn()` (goes in phase 5) |
| **Views and words**, not a trigger's at all | `called()` (words, so the edge), `actions()` and `describe()` (the view), the view half of `standing()`; `rateLimited()` probably folds into the `occurrence.Trigger` value |

What to check: that `standing()` pulls apart cleanly, that `onSchedule` and `onEvents` differ at the core only in their stream, and that nothing the dispatcher needs is hidden in the automation's half.

## Open

- Whatever the vetting of the trigger's split turns up.
