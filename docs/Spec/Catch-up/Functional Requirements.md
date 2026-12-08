Back to [[Home]]. See also [[Spec/Catch-up/Technical Requirements|Catch-up Technical Requirements]]. Why: [[Spec/Catch-up/Technical Decisions|Catch-up Technical Decisions]]. The app: [[Spec/Requirements/Functional/Functional Requirements|Functional Requirements]].

Some routines and hooks redo the same thing each time (signing in, syncing a mirror): the latest run that worked makes earlier failures irrelevant. Others produce something of their own each time (a day's timesheet): a run that works today leaves yesterday's hole. These pages describe telling them apart, showing the holes, and filling them. Until it ships, its requirements live here, then move into the main spec pages.

## Words
- **Occurrence**: one time a routine or hook was due to run: a routine's scheduled time (at any frequency) or a time I backfilled, or each event a hook's watcher gave it
- **Gap**: an occurrence of a routine or hook whose runs stand alone, within its catch-up window, that no run succeeded at and that I haven't dismissed, whatever the reason

## Each run
- **Each routine (an LLM prompt or a program) and each hook says how its runs relate** (`each-run`): `supersedes-previous` (a run that works makes the earlier ones that didn't irrelevant) or `stands-alone` (each run's result is its own, so a later success doesn't make up for an earlier failure). The default is `supersedes-previous`, as before
- **Set in its file** (`autonomator.each-run`, `each-run` in a `program.yaml`), and overridden in its settings like its staleness
- **Shown** on its screen beside its schedule (or what it acts on), in words: "Each run replaces the last" or "Each run stands on its own"

## Gaps
- **Every occurrence counts** for one whose runs stand alone: one it didn't run, and one whose run didn't succeed, is a gap. It has at most its latest 1000 gaps, shown as "1000+": older ones, backfilled ones included, aren't shown or caught up until newer ones close
- **Paused, off or not yet turned on**: that time has no occurrences, so no gaps; once it's on, whatever keeps it from running leaves them. Pausing and resuming keeps the gaps from before
- **Turning it on, changing its schedule or making its runs stand alone starts afresh**: only the occurrences at or after it count (a hook's, the events it gets from then on)
- **The catch-up window** (`catch-up-window`, default 14 days, set like its staleness) bounds them: older occurrences stay in its history but are no longer gaps
- **A gap closes** when a run of that occurrence succeeds, or when I dismiss it: one gap, or all of them (turning yellow back to green), counted as done as a success would be, for good. Dismissing isn't a run: run listings don't show it, and a run whose occurrence I dismissed keeps its outcome, marked dismissed
- **Starting afresh doesn't clear them**: when a permission change makes past outcomes stop counting, gaps still count, since the missing result is still missing
- **Shown** on its screen: the number of gaps, with why it's yellow, beside **Resolve Missed Occurrences…** (next to Run and Pause), and the number of gaps in its row; its yellow reason in the menus opens its screen on it
- **Resolve Missed Occurrences…** is one dialog: Catch Up and Dismiss side by side, what each does folded under them, and each opens its own dialog: the gaps it takes (each one's due time, latest outcome and reason) in a small table that scrolls, all of them (none is picked), and its confirm. Dismissing one gap is the CLI's (`dismiss <name> <occurrence>`)
- **Its runs** are listed in time order like any other, catch-up runs among them; a run whose occurrence was dismissed keeps its outcome, marked dismissed

## Health
- **Runs that supersede** keep today's rule: its health is its last run's
- **Runs that stand alone**: its last run failing is red, as for any routine or hook. When its last run succeeded but it has gaps, it's **yellow**, with a reason saying how many and the oldest ("3 runs to catch up, the oldest Mon 1 Dec 09:00"). With no gaps and its last run fine, it's green
- **Yellow means something to see to that isn't broken**: a notification to acknowledge, or gaps to catch up. Red still wins; the reason opens its screen on its gaps
- **Notifications**: turning yellow for gaps notifies nothing (the failure or miss behind a gap already turned it red, which did)

## Catching up
- **Catch up** (on its screen, in its menu, `routines catch-up <name>`, `hooks catch-up <name>`) runs its gaps, each as it would have run at its occurrence: a routine with its occurrence's time as its own (the date and time its prompt or program is given), a hook with the event it missed
- **Bounded**: one catch-up takes at most the 20 oldest gaps; with more, it says how many are left, and catching up again takes the next ones
- **One at a time, oldest first, in the background**: the gaps run one after another without me starting each, as the app's background work, so closing a window doesn't stop them. Each takes its turn by the routine's usual rules (the run queue for a routine in it; a routine never overlaps itself)
- **A failure doesn't stop it**: every gap taken is tried; one that fails stays a gap with its new reason, and the rest go on
- **When it's done**, one notification says how many were caught up and how many failed (and, when it was stopped, how many weren't run), opening its screen on its gaps. A catch-up run that fails doesn't turn it red: its last scheduled run's outcome still decides that
- **Seeing it first**: `catch-up --dry-run` lists the gaps it would take, in order, without running them; Catch Up's dialog shows the same list to confirm, with how many are left beyond it
- **Progress**: while it runs, its screen shows how many were caught up, failed and are left, and Stop in place of Run
- **Stopping**: stopping it ends the current run (recorded as stopped) and runs no more; the gaps not run stay gaps, and nothing is recorded for them
- **The usage limit** doesn't hold catch-up back, as for a run I start; over the limit it warns first
- **Offered only when there are gaps**, and on a remote's routine or hook as any other action is (not on the relay, which only shows its yellow and its number of gaps)

## Backfill
- **Backfill** (`routines backfill <name>`) makes occurrences a routine never had and catches them up: its schedule's occurrences on past days (`--from`, `--to`: before it existed, say), and one-off times whether its schedule has them or not (`--at`: a Saturday for a weekdays routine). They're gaps until each succeeds or I dismiss it, whatever its window, and changing its schedule keeps them
- **Then a catch-up**: the oldest 20 gaps, one at a time in the background, with the same progress, `stop`, notification and `--dry-run`; catching up again takes the ones left. One that fails is a gap like any other
- **Runs that stand alone only**: one whose runs supersede has no gaps, so it's refused, as its catch-up is
- **Routines only**: a hook's occurrences are events, which the app doesn't make up
- **At most 1000 occurrences** in one backfill; more is refused, to be asked in smaller spans
- **Its runs say so**: a backfilled occurrence's run has trigger `backfill`, a gap's catch-up run `catch-up`, so a program's `PA_TRIGGER` and `runs` tell them apart
- **A routine covering the previous workday** is backfilled with the day after the one to cover: for a Friday, the following Monday

## Hooks
- **A hook's occurrences are its events**: every event its watcher gave it is one, so its gaps are events whose run didn't succeed and every event it dropped unrun, whatever the reason; an event its watcher prints again after it was acted on isn't missed again
- **Catching up a hook** runs it again with each gap's event, as it was; the event's data comes from outside, as it did the first time
