Back to [[Home]]. See also: [[Plans/Problems|Plan: problems]].

# Plan: a minimal hook

What a hook is today bundles two things: what runs and when, and everything an installed thing carries. I want a minimal hook that a gatherer can be, with the automation implementing it and more. This starts once [[Plans/Problems|the problems plan]] has merged; that plan leaves room for it (gatherers go through the automations' clock and dispatcher, and "a gatherer isn't a hook" is kept to the daemon's wiring).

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

**A hook is something that runs, and when:**

```go
type Hook interface {
    Node                          // Name, Target, Problems, Below
    Trigger() Trigger             // when: a schedule, or a stream's events
    Run(ctx context.Context) error
}
```

- **The dispatcher gives every hook the same things:** one clock and one dispatcher, a run history (outcome, error, duration), and a place in the graph as a node whose problems come from its runs.
- **`Trigger` is only the when:** the next time for a schedule, or the events of a stream.
- **A plain hook's runs supersede each other.** A run that works makes earlier failures irrelevant, so a plain hook has no gaps and no catch-up. Treating each run as standing alone (gaps, catch-up) is part of the automation.

**An automation is a hook, and more.** Everything about being installed is the automation's:
- the file, folder, source, description and settings section;
- trust and approval, secrets and settings values;
- the prompt or the program, which the automation's `Run` dispatches to;
- dependencies (its `Below`);
- turn-on steps, write warnings, review, `describe` and `inspect`;
- memories and declared outcomes;
- each run standing alone (gaps and catch-up), and batching.

**A gatherer is a plain hook.** Its `Run` is Go code shipped with the app, so:
- it's trusted as part of the app and needs no approval;
- it has no dependencies: as Go code, it handles what it needs in Go;
- its runs always supersede each other: a missed check simply runs next time;
- it doesn't batch.

**What this unifies.**
- **A failing gatherer is a failing hook.** A gatherer that couldn't ask is just a hook whose last run failed, so the "can't check X" problem is the failed-run problem every hook has. A gatherer's own error recording goes.
- **Gatherers can listen to streams,** not only run on a schedule:
  - The installations gatherer on a stream watching the hooks folder replaces commands telling the daemon a definition changed, and catches edits made outside the CLI too.
  - A permissions gatherer could listen for the OS's permission changes instead of checking every minute.

**Remotes publish; nothing gathers them.** A remote runs its own gatherers, keeps its own state and judges its own tree; all it publishes is what goes through the protocol: its verdict and the problems its walk found. Locally, a remote's node holds only its connection (reachable, or the session's error) and what the remote published. The session is a stream (the remote's events, with `remoteKeeper` as its source), and a plain hook on it writes each event onto the remote's node. So remotes need no gatherer of their own kind.

## Open

- Whether `Trigger` and the automation's extras split cleanly, or whether some of the 15 trigger methods turn out to be needed by every hook.
