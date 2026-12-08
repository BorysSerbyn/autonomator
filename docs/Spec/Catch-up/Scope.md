Back to [[Home]]. The pages: [[Spec/Catch-up/Functional Requirements|Functional Requirements]] · [[Spec/Catch-up/Technical Requirements|Technical Requirements]] · [[Spec/Catch-up/Technical Decisions|Technical Decisions]]. The app: [[Spec/Scope|Scope]].

## What it is
- **Each run**: each routine (an LLM prompt or a program) and each hook says whether a run supersedes the previous ones or stands on its own
- **Gaps**: for ones whose runs stand on their own, every occurrence within a window without a successful run is a gap, and gaps make it yellow once its last run works
- **Catch up**: one action runs its oldest 20 gaps as they would have run, in background batches of 5, trying every one; gaps can also be dismissed without running

## Not in it
- **Catching up from the relay**, which stays read-only
- **Gaps for runs that supersede**: their health stays their last run's

## Build order
1. **Occurrences in history**: the `occurrence` field, missed occurrences recorded one by one, hooks' events kept
2. **The setting and gaps**: `each-run`, `catch-up-window`, gaps in run status and rows, yellow health, dismiss
3. **Catch-up**: the command, background batches, the notification, the action
4. **The frontends**: gaps on the screens, Catch up and Dismiss (one, or all, turning it green), the setting in words
5. **Templates**: Chrono's timesheets as `stands-alone`
