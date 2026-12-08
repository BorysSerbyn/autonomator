Back to [[Home]]. See also [[Spec/Catch-up/Functional Requirements|Catch-up Functional Requirements]], [[Spec/Catch-up/Technical Requirements|Catch-up Technical Requirements]]. The app's: [[Spec/Technical Decisions|Technical Decisions]].

## Decision: each run either supersedes the previous ones or stands alone, defaulting to supersede
What tells gcloud-login from timesheets is what a run covers: the same state each time, or a result of its own. Saying so is one setting on the routine or hook; health and catch-up follow from it. Superseding is how health has always worked, so it's the default and nothing changes until I mark one.

### Rejected
- **"Idempotent"**: it means running twice does what running once does, which is close but not the point; the point is whether a later run makes up for an earlier one
- **A boolean** (`catch-up: true`): it names a consequence, not what the runs are, and reads as a switch for a button

## Decision: gaps make it yellow, not red
Nothing is broken when the last run worked: there's a hole to fill when I have time. Yellow already means something to see to that isn't failing, and red stays for what's broken now. The failure behind a gap already turned it red and notified, so the gap itself notifies nothing.

### Rejected
- **Red until caught up**: red for a week over one missed day, hiding what's actually failing
- **Green with a count**: nothing would bring me back to the holes

## Decision: catch-up is bounded, and runs to the end in the background
Twenty gaps is about four working weeks of a daily routine: enough for a holiday, not an unbounded backlog of model runs. They run one at a time, oldest first, finishing everything without me: a routine's runs take turns anyway, so running several together would only change their order. A failure is one occurrence's problem, so the rest go on, and one notification at the end says what's left.

### Rejected
- **Everything in the window at once**: a long absence would queue hours of runs and spend without a look
- **One run per press**: a button to press twenty times for what one press should do
- **Several at once**: they'd wait on each other for the routine's turn, in whatever order they got it
- **Stopping at the first failure**: one bad day would hold every other day back

## Decision: a routine's occurrences are computed from when it was on
A routine's occurrences follow from its schedule, so they're worked out rather than written down: the scheduler keeps when the routine was first turned on, its schedule last set or its runs came to stand alone, and the spans it was paused or off, a few times per routine. A changed schedule starts afresh, since the occurrences before were another schedule's, and so do runs that come to stand alone, since a routine doesn't owe catch-ups from before it promised them. Only the latest occurrence it didn't run is recorded as missed, as for every routine: that's the run it didn't do, the rest are gaps. The gap check walks its occurrences newest first and stops at 1000 gaps, so an every-minute schedule over a long window costs time, not memory, and history is read a file at a time, keeping only what each occurrence's gap needs.

### Rejected
- **Storing per-occurrence missed records**: a changed schedule would need its history, and a frequent schedule over a long absence would write a record per occurrence
- **Counting the old schedule's occurrences after a change**: a log of every schedule it had, for a case where starting afresh is what I mean

## Decision: occurrences are computed in one package
When something happens or happened is one set of rules: a schedule's next occurrence, the latest due, the ones while a routine was on, the backfilled ones, a hook's events, and whether one is too late to start (past its staleness). They live in `occurrence`, which builds them in memory from what a routine is (its schedule, when it was on, its backfilled times) and hands them out lazily, newest first into the past or oldest first into the future, for as long as the caller takes them. It knows nothing of runs or health: the scheduler takes the latest due, the gap check takes the past and checks each against the successes and dismissals, catch-up and backfill take the oldest they want, and `show` the next ones. Each consumer bounds what it takes; the gap check's 1000 is its own.

### Rejected
- **Each consumer stepping through cron itself**: the scheduler's latest due, the gaps' walk, a backfill's days and `show`'s next times were four loops over the same schedule, each with its own idea of the bounds
- **A cap in the package**: a limit that suits gaps would cut the scheduler's or a backfill's walk short

## Decision: gaps are worked out when something changes them
Working out an every-minute routine's gaps means going through some 20,000 runs. What's recorded of a routine works out its gaps at once: a run ending, a dropped event, a dismissal, a backfill. The daemon's pass works them out again only when a routine's config or its time on changed, or every 5 minutes, for occurrences that passed without a run; the other passes keep those recorded. A run's record isn't written again once it has ended, so a process reads each one once and keeps what a gap needs of it: after the first time, an every-minute routine's gaps take tens of milliseconds, not over a second.

### Rejected
- **Working them all out on every pass**: over a second of reading for each every-minute routine, every 30 seconds
- **A cache file of outcomes**: a second record of the runs to keep in step with them; reading each once per process is enough

## Decision: a catch-up's end opens its gaps through show-run
Its notification is about a routine or a hook, like a failure's, so a click answers `show-run` for it, with `gaps` true saying to open its screen on its gaps. A frontend that doesn't know `gaps` still opens the right screen.

### Rejected
- **A new click action (`show-gaps`)**: a frontend that doesn't know it would open nothing

## Decision: any occurrence without a success is a gap, whatever the reason
A gap means a result is missing, and it's missing whether the run was missed, failed, needed a sign-in, was held back by the usage limit, was stopped, or never happened because the routine couldn't run (a folder missing, a permission lost). So every occurrence is treated the same way, and only a success or dismissing it closes one. Time while it's paused or off (`enabled` false), or not yet turned on, has no occurrences: not running it then is my choice, and a routine I've only just made mustn't start with a backlog. Once an occurrence has succeeded (or been dismissed), it's closed for good: a watcher printing an old event again, after it forgot it, mustn't reopen it.

### Rejected
- **Some reasons not counting** (a stopped run, an occurrence a later one followed within its staleness): each needs its own branch and its own question, and none changes that the result is missing

## Decision: a catch-up has its own stop request
Its runs end when it does, so they watch nothing themselves; the routine's stop request stays for its other runs. With one file for both, whichever watcher saw it first would take it: a catch-up run ending would take a stop meant for the catch-up, or a catch-up one meant for a scheduled run waiting behind it.

### Rejected
- **One request per name for both**: the wrong one stops, or none does

## Decision: backfill makes occurrences and hands them to catch-up
Backfilling and catching up both run occurrences as of their times; the only difference is where the occurrences come from. So a backfill only adds times to the routine's backfilled ones, and catching up does the rest: the runs, progress, `stop` and the notification. They're kept as times until each succeeds or is dismissed, since nothing about the schedule says they exist, and a schedule change leaves them, as they were never its occurrences. A routine whose runs supersede has no gaps, so it has nothing to backfill into.

### Rejected
- **A run as of a past day beside it**: two ways to run as of a time, with two sets of rules
- **Backfilling hooks**: their occurrences are events, which would have to be made up

## Decision: dismissing is kept apart from runs
Dismissing a gap says its result isn't missing, as a success would; it isn't a run, so it isn't a run record that listings would have to leave out. Each routine's and hook's dismissals are a small file of occurrences, read beside its records when gaps are worked out, and pruned to its window when written.

### Rejected
- **A record with an outcome of its own**: a run that never ran, in every listing of runs unless filtered out
