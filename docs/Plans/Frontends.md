Back to [[Home]]. See also: [[Complexity analysis/Frontends|Complexity analysis: frontends]], [[Plans/Problems|Plan: problems]].

# Plan: frontends

The fixes that follow from [[Complexity analysis/Frontends|the frontends analysis]]. In progress on `frontends-decomplexify`.

On the feature branch `frontends-decomplexify`; each phase on a branch of its own, merged into it when done, one review of the whole before `main`. Each suspected bug is confirmed first, and fixed in the phase of its area. Swift can't be built or tested on Linux: Swift changes stay as small as the fix allows and are reported unverified.

What every phase holds to:
- **The CLI is a frontend's only way to a core** (for the relay, `serve` and its protocol). Its `--json` views carry whatever any screen needs (words ready to show, targets, which actions apply now, flags such as `review`), and nothing shaped for one frontend.
- **Health, doctor, setup and status reasons will change a lot.** No phase builds on how they work today; where one touches them, it narrows what the frontends read of them, and anything that would tie into them waits (below).
- **Words come from the core, with the view they're about**, as `*Text` fields already do (`GapsText`, `StateText`, `Progress.Text`). Words that explain what the app does move when their phase touches them; a button's label stays in each frontend. No catalog.
- **A typed client is generated from `contracts/cli.yaml`**, for Swift and for Go (the tray and the windows app), and replaces the hand-written command wrappers. A view's `actions` stay, to say which actions apply now and with what flags; the screen calls them through the client.
- **`core/serve` gets no follower and no words**: the relay's copy of `remoteKeeper` stays, as Technical Decisions chose.

Phases, in order:

| # | Phase | What it removes from the explanation |
|---|---|---|
| 1 | **Clicks.** Swift's `Target` carries `review`, and the macOS menu's rows follow each entry's `target`; the `remotes` commands word each remote (`stateText`), and the windows app shows it. Bugs: macOS dropping `review`, `stateText` missing. | "macOS opens it differently", and a second wording of a remote's state |
| 2 | **Turning on.** A `turn-on` asks for a review exactly when its action has `review` (the core already sets it whenever turning on would trust anything); `needsReview` and the views' `trusted` and `trustedToo` checks go from both frontends. | A second copy of the review rule, twice |
| 3 | **The generated client.** `make contracts` writes a client per language from `cli.yaml`: a function per command, its arguments and flags typed, its `--json` output decoded into the generated types. `CLI.swift`'s wrappers and the tray's `internal/cli` command functions go; what stays is running the executable, its errors and `status --watch`. `runs show --open` answers `--json` too, so every command has one shape; the notification filters' flags sit at their call sites until phase 4. | About 70 hand-written wrappers, and every hard-coded argument list |
| 4 | **Acknowledging.** `notifications ack --all` acknowledges what `list --waiting` shows, remotes' included; each notification filter in `paths`' words carries the flags it lists with. Both frontends' list-then-ack and their filter mappings go. This reverses the decision that kept `ack --all` to the core's own; the filters' flags are `waiting` and `source`, as `notifications list` takes them. | Two copies of "acknowledge all" and of the filters' flags |
| 5 | **Template updates.** `templates override` takes the choice and skips the rest itself; `toSkip`, `unticked` and the second command go. Done as `templates override --skip-rest`; Not now is `templates skip --all`, so the frontends' name lists go too, and so do the windows app's "couldn't leave the others" banner and Swift's error after a successful override. | The skip rule, twice |
| 6 | **Update state.** `update status` answers with one state: installing (its tag) merged from the progress, and a short note of where it stands in words. The tray's and Swift's merging of `installing`, their notes and the badge mappings go. Done as `update status`'s `progress` (what `update progress` gives, replacing `installing` and `installingTag`), `note` and `badge`; the frontends no longer call `update progress`, and the windows app's `nav.UpdatesBadge` goes too. | Three update shapes merged three times |
| 7 | **Run records.** Old records' `writes` are converted to `calls` once (a migration); the truncation notes come from the core. Both fallbacks and both note texts go. Bug: tool calls shown differently. Done as the migration `writesAsCalls` (a dry run's writes become `intercepted` calls) and `runs show --json`'s `clipped` on each clipped call and on a clipped program output; the CLI's own text lost its writes fallback too. The bug was real: the windows app listed old writes as tool calls, autonomator-ui as a separate list of writes. | The old record shape, and two copies of its words |
| 8 | **Actions that settle.** Memories (list, add, remove) are actions on the view, called through the client; an action answers once its effect shows (or with the new view), so the frontends' per-action predicates go, and `PendingAction` shrinks to a label while a command runs. Bugs: run now settling differently, memories half offered. Done as `start` answering once run status shows its run (`App.Started`); `stop`, `pause`, `resume` and `trust --yes` already answered once written. `PendingAction` and `pendingAction` are a label while the command and the screen's reload run: no predicates, timeout or token, and the windows app's `release` test helper and `PendingTimeout` go. Both bugs were real: Swift waited for Stop to be offered, the windows app for `running`; Swift listed memories through the `memories` action and added and removed them through the client, and now lists them through the client too, as the windows app does. | Every "until" predicate |
| 9 | **The Linux seam.** The core fills `command` on every target; the tray hands the windows app the target as it is, and the windows app maps it once. `Window.Args`, `window()`'s parsing and `screens` go. | A private argument protocol between the tray and its window |

Waits on [[Plans/Problems|the problems plan]] (health, doctor, setup, status reasons):
- Frontends branching on setup step kinds and action names, and the auto-step bug (Swift takes every action, the windows app only the first)
- Which window opening the app shows (`reopenWindow`), and what `show-app` means
- The sidebar's "N to do" badge from `setupLeft`
- Ranking what matters most (running, then error or attention) and giving remote entries with the local ones, so the menus' `MenuRow`, `bounded`, `rank` and remote-row re-reads go: the rank is built on health, and the entries are run status's
- The relay's own verdict, its summary fallback and its hint
- What a remote section's header says: Swift picks a status reason, the windows app the raw state

Not planned: navigation and the light stay in each frontend; time formatting stays as it is; no shared test vectors; no follower in `core/serve` unless Borys reverses that decision.
