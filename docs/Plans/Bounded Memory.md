Back to [[Home]]. See also: [[Plans/Problems|Problems, and a tree of statuses]] · [[Plans/Future|Future plans]].

# Bounded memory

Nothing the app keeps grows without a bound. A study of the code after the problems plan found what does, measured where it could be (one page of 20 runs out of 50,000 took 1.2 s and 943 MB), and this plan bounds each.

## The model (decided)
Everything kept is one of three things, each bounded its own way:
- **State, what's true now:** in memory, a fixed size per installed thing, so it grows only with what's installed. Status is judged from it and never touches the disk.
- **History, what happened:** on disk, kept by age and by count, and read a page at a time.
- **Text from outside** (a model's reason, a run's or a stream's error, a notification's title and body, a remote's message): cut to a fixed length where it enters. With every text capped, a status's size is "what's installed × a constant", and so is its problems list, which needs no limit of its own.

## Runs (decided)
- **In memory, per automation:** its current runs (running and queued), its last finished run, its open occurrences (the times it was due and didn't succeed: its gaps, at most 1,000), and the time and cost of its runs of the past week, for the budget meter. The clock adds an occurrence when it comes due; a success, a catch-up or a dismiss closes it. The 14-day cache of every ended run (`history.ended`) goes.
- **Read from disk at known moments:** once when the daemon starts, a scan of the catch-up window reading only a run's small fields, to build the above; after that, a run that ends updates it as a state change. `runs`, `runs show`, logs and the relay's page read one page at a time: a run file's name is its start time, so the folder listing is the index, a page continues from a place in its order, and only the runs on the page are decoded.
- **Kept by age and by count per automation,** never inside its catch-up window.
- **One run record** caps its stored events, its tool calls and their arguments, marked clipped as tool results already are.

## Everything else (decided)
| What grows | Bound |
|---|---|
| Text from outside | Cut where it enters: about one line for anything in status, a few KiB for a notification body |
| Notifications waiting to be acknowledged | At most so many per automation; past it a new one is refused and the automation shows a problem until some are acknowledged. None waiting is dropped |
| The app's own streams (`watch the status`, `follow <remote>`) | A line may be as long as a protocol message (64 MiB); my own streams keep 1 MiB. A line over the limit is never skipped silently: it's the stream's problem |
| Trees queued for a status reactor | It acts on the newest only, since a tree replaces the ones before it. A red that turns green inside one batch isn't told |
| The daemon's log on macOS and Windows | Capped in size, one previous file kept; a bug report reads its tail. Linux's journald bounds its own |
| The relay's notification IDs already shown | Trimmed like a stream's seen IDs, not kept until it reconnects |

Already bounded and enough: notifications kept (200, 30 days), tool and program output, batches, a poll's output, protocol messages, the MCP change log, the frontend log, `state.json` written only when it changed.

## Done when
Every row above holds, the docs say each bound once (Functional and Technical Requirements, a decision each where there's a why), and a test shows a page of runs costs a page and the catch-up window survives retention.
