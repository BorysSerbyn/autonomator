---
name: regression-qa
description: Ten scenarios run by hand against a throwaway daemon with the UI left open, to catch what a long-running frontend misses and tests don't. Use before tagging a release, and whenever asked to check by hand that the app still works after a change.
---

# Regression QA

Tests run every command in a fresh process, and the frontends live on commands that stay running. What a long-running process keeps for itself and never refreshes passes every test and breaks the app. These scenarios are run by hand, and I'm told how each went.

## How they're run
- Against a throwaway daemon built from the commit being checked: its own `--config` and HOME, names nobody would use for real. Never my installed app, and never my session bus, where my real secrets are: the daemon runs in a sandbox with a bus and an unlocked keyring of its own, so the app can start green
- With the UI open before the first scenario and left open to the last. None may need it restarted
- The UI is what the frontends read (`status --watch`, `automations list --watch`, `notifications list --watch`) and, on Linux, the tray and the window in a sandbox with a session bus of its own. The macOS app can't be opened from here: say so, each time
- One that fails comes to me with what was printed. One that couldn't be run is reported as not run, never as passed

## The scenarios
1. **Add an automation by command.** It appears in the list within seconds
2. **Drop a prompt file into the folder.** It appears too
3. **Delete one.** It goes, and the others stay
4. **Pause one, then resume it.** Its row goes grey and comes back
5. **Run one by hand.** It shows as running, first in the list, then its outcome
6. **Make a run fail.** The automation and the app turn red with the reason; a later run that works turns them green
7. **Send a notification that needs acknowledging.** It's delivered once, the app stays yellow until it's acknowledged, then clears
8. **Edit a prompt file in place.** A new schedule changes its "Next"; breaking the file shows a problem, and fixing it clears it
9. **Stop the daemon, then start it.** The UI goes red saying the daemon isn't running, and everything comes back by itself
10. **Connect a second throwaway core as a remote, then stop its daemon and start it again.** Its automations appear in their own section, the remote is red while it's down, and they come back
