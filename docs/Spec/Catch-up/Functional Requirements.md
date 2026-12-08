Back to [[Home]]. See also [[Spec/Catch-up/Technical Requirements|Catch-up Technical Requirements]]. Why: [[Spec/Catch-up/Technical Decisions|Catch-up Technical Decisions]]. The app: [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]].

Some routines and hooks redo the same thing each time (signing in, syncing a mirror): the latest run that worked makes earlier failures irrelevant. Others produce something of their own each time (a day's timesheet): a run that works today leaves yesterday's hole. These pages describe telling them apart, showing the holes, and filling them. Until it ships, its requirements live here, then move into the main spec pages.

## Words
- **Occurrence**: one time a routine or hook was due to run: a routine's scheduled time (at any frequency), or the event a hook acted on
- **Gap**: an occurrence of a routine or hook whose runs stand alone, within its catch-up window, that has no successful run: it was missed, failed, needed a sign-in or was held back by the usage limit, and hasn't been caught up or dismissed

## Each run
- **Each routine (an LLM prompt or a program) and each hook says how its runs relate** (`each-run`): `supersedes-previous` (a run that works makes the earlier ones that didn't irrelevant) or `stands-alone` (each run's result is its own, so a later success doesn't make up for an earlier failure). The default is `supersedes-previous`, as before
- **Set in its file** (`automator.each-run`, `each-run` in a `program.yaml`), and overridden in its settings like its staleness
- **Shown** on its screen beside its schedule (or what it acts on), in words: "Each run replaces the last" or "Each run stands on its own"

## Gaps
- **Every occurrence counts** for one whose runs stand alone: each one missed while the computer was asleep or off (past its staleness) is recorded on its own, and so is each run that failed, needed a sign-in or was held back by the usage limit. One absence records at most its latest 1000, and a count of 1000 or more shows as "1000+"
- **Not gaps**: occurrences while it was paused or off, or couldn't run at all (untrusted, a folder or permission missing), runs I stopped, and an occurrence still within its staleness when a later one came (that one ran instead)
- **The catch-up window** (`catch-up-window`, default 14 days, set like its staleness) bounds them: older occurrences stay in its history but are no longer gaps
- **A gap closes** when a run of that occurrence succeeds (caught up, or run by hand as of it), or when I dismiss it: one gap, or all of them, for good. Dismissing is kept in its history
- **Starting afresh doesn't clear them**: when a permission change makes past outcomes stop counting, gaps still count, since the missing result is still missing
- **Shown** on its screen: each gap, when it was due and why it's a gap (missed, failed, needed a sign-in, held back by the usage limit), with Dismiss; and the number of gaps in its row

## Health
- **Runs that supersede** keep today's rule: its health is its last run's
- **Runs that stand alone**: its last run failing is red, as for any routine or hook. When its last run succeeded but it has gaps, it's **yellow**, with a reason saying how many and the oldest ("3 runs to catch up, the oldest Mon 1 Dec 09:00"). With no gaps and its last run fine, it's green
- **Yellow means something to see to that isn't broken**: a notification to acknowledge, or gaps to catch up. Red still wins; the reason opens its screen on its gaps
- **Notifications**: turning yellow for gaps notifies nothing (the failure or miss behind a gap already turned it red, which did)

## Catching up
- **Catch up** (on its screen, in its menu, `routines catch-up <name>`, `hooks catch-up <name>`) runs its gaps, each as it would have run at its occurrence: a routine with its occurrence's time as its own (the date and time its prompt or program is given), a hook with the event it missed
- **Bounded**: one catch-up takes at most the 20 oldest gaps; with more, it says how many are left, and catching up again takes the next ones
- **In batches, in the background**: the gaps run in batches of 5, one batch after another, without me starting each; the batches run as the app's background work, so closing a window doesn't stop them. Within a batch, runs follow the routine's usual rules (one at a time for a routine in the run queue; a routine never overlaps itself)
- **A failure doesn't stop it**: every gap taken is tried; one that fails again stays a gap with its new reason, and the rest go on
- **When it's done**, one notification says how many were caught up and how many failed again, opening its screen on its gaps. A catch-up run that fails doesn't turn it red: its last scheduled run's outcome still decides that
- **Seeing it first**: `catch-up --dry-run` lists the gaps it would take, in order, without running them; the Catch up button shows the same list to confirm
- **Stopping**: stopping it ends the current run and drops the gaps not yet run; they stay gaps
- **The usage limit** doesn't hold catch-up back, as for a run I start; over the limit it warns first
- **Offered only when there are gaps**, and on a remote's routine or hook as any other action is (not on the relay, which only shows its yellow and its number of gaps)

## Hooks
- **A hook's occurrences are its events**: its gaps are events whose run failed or needed a sign-in, and events dropped for being older than its staleness, when the event was kept; an event its watcher prints again after it was acted on isn't missed again
- **Catching up a hook** runs it again with each gap's event, as it was; the event's data comes from outside, as it did the first time
