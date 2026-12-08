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
Twenty gaps is about four working weeks of a daily routine: enough for a holiday, not an unbounded backlog of model runs. Batches of five, one after another, keep one press from flooding the queue while still finishing everything without me. A failure is one occurrence's problem, so the rest go on, and one notification at the end says what's left.

### Rejected
- **Everything in the window at once**: a long absence would queue hours of runs and spend without a look
- **One batch per press**: a button to press four times for what one press should do
- **Stopping at the first failure**: one bad day would hold every other day back

## Decision: occurrences are recorded one by one only when runs stand alone
For runs that supersede, one "missed" says all there is to say; for ones that stand alone, each missed occurrence is a result that's missing, so each needs its record to be caught up. Recording them only when it matters keeps history as it is for everything else.

### Rejected
- **Every missed occurrence for everything**: a laptop closed for a week fills an hourly routine's history with misses nobody will act on

## Decision: one absence records at most its latest 1000 missed occurrences
Writing a thousand small records is cheap, so the cap is generous: it only stops a frequent schedule over a long absence from writing without end. Past it, the count shows as "1000+", since the older ones weren't recorded.

### Rejected
- **No cap**: an every-minute routine away for two weeks would write twenty thousand records in one pass

## Decision: a catch-up's end opens its gaps through show-run
Its notification is about a routine or a hook, like a failure's, so a click answers `show-run` for it, with `gaps` true saying to open its screen on its gaps. A frontend that doesn't know `gaps` still opens the right screen.

### Rejected
- **A new click action (`show-gaps`)**: a frontend that doesn't know it would open nothing

## Decision: any occurrence without a success is a gap, whatever the reason
A gap means a result is missing, and it's missing whether the run was missed, failed, needed a sign-in, was held back by the usage limit, was stopped, or never happened because the routine couldn't run (untrusted, a folder missing). So history and the scheduler record every occurrence the same way, and only a success or dismissing it closes one. The one exception is time while it's paused or off (`enabled` false), which is my choice not to run it, so it has no occurrences. Waiting to be trusted or turned on isn't modelled as off, so it leaves gaps. Once an occurrence has succeeded (or been dismissed), it's closed for good: a watcher printing an old event again, after it forgot it, mustn't reopen it.

### Rejected
- **Telling reasons apart** (stopped or skipped not gaps, can't-be-scheduled time as off, a slot within its staleness superseded by the next): each needs its own branch and its own question, and none changes that the result is missing

## Decision: a catch-up has its own stop request
Its runs end when it does, so they watch nothing themselves; the routine's stop request stays for its other runs. Sharing one file let whichever watcher saw it first take it: a catch-up run ending took a stop meant for the catch-up, or a catch-up took one meant for a scheduled run waiting behind it.

### Rejected
- **One request per name for both**: the wrong one stops, or none does

## Decision: backfill is a catch-up of occurrences it makes
Backfilling and catching up both run occurrences as of their times; the only difference is which ones. So backfill is the catch-up command with another selection: the slots of days I name, or one-off times its schedule doesn't have, less those already done. One runner gives both the batches, progress, `stop` and notification, and a one-day backfill is how a routine runs as of a past day. The occurrences it makes aren't recorded until they run: one that fails is then a gap like any other, and asking again takes the ones left.

### Rejected
- **Writing fake missed records for the backfilled times**: records that no run made, to be told apart from real ones
- **Keeping `run --date` beside it**: two ways to run as of a time, with two sets of rules
- **Backfilling hooks**: their occurrences are events, which would have to be made up

## Decision: missed slots are recorded, not computed from the schedule
Computing a routine's gaps from its schedule would need, besides its records, when it was on and what its schedule was at each time, since a changed schedule would otherwise invent slots it never had and lose ones it did; that's a log of its settings over time that nothing keeps today. Recording each missed slot as the scheduler passes it is a few lines where the scheduler already decides what's missed, and keeps each gap's reason. Either way it's bounded: the scheduler holds at most the latest 1000 slots of one pass, a backfill at most 1000, and `Gaps` keeps the latest 1000.

### Rejected
- **Gaps computed from the schedule, an on/off log and the successes**: a new log of enabled and schedule changes, to save writing records the scheduler already knows about

## Decision: dismissing is kept apart from runs
Dismissing a gap says its result isn't missing, as a success would; it isn't a run, so it isn't a run record that listings would have to leave out. Each routine's and hook's dismissals are a small file of occurrences, read beside its records when gaps are worked out, and pruned to its window when written.

### Rejected
- **A record with an outcome of its own**: a run that never ran, in every listing of runs unless filtered out
