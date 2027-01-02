Back to [[Home]]. See also [[Guides/Routines|Routines]], [[Guides/Writing a hook|Writing a hook]], [[Guides/Settings|Settings]], [[Guides/Troubleshooting|Troubleshooting]].

The menu bar app (autonomator-ui, macOS) starts at login. On Linux the tray takes its place: see [[#The Linux tray|The Linux tray]]; on Windows too: [[#The tray on Windows|The tray on Windows]]. It's an hourglass in the menu bar with a status dot, and one window for everything else; everything it does is also a `autono` command.

**Quit** stops the app: the menu bar app and the daemon, so no routine runs until you open it again. Both start again at your next login, as before. **Opening the app** (**Autonomator** in `~/Applications`, Spotlight or Launchpad) starts the daemon if it isn't running; opening it while it runs opens **Setup** while setup has steps left, else **Settings** (a click on one of its notifications opens only what it's about). In a terminal, `autono login-items stop` and `autono login-items start` do the same.

## The dot
| Dot | Means |
|---|---|
| Green | Every enabled routine is fine |
| Green, pulsing | A routine is running |
| Yellow | Nothing is wrong, but a notification waits for you to acknowledge it (anything red wins) |
| Grey | No automations are enabled |
| Red | Something needs you: a routine failed, was missed or skipped, needs a sign-in or can't be scheduled; setup isn't finished; or the daemon isn't responding |

## The menu
- The version, then the status: "All good", or **why it's red**, one line per reason. While routines' notifications wait for you to acknowledge them, a line says how many of each routine's wait, with a yellow dot: click it for [[#Notifications]]. A run that failed, needs a sign-in, or was skipped or missed has a red dot before it. Hover a reason for the detail; click it to open its routine's (or hook's) screen on the run it's about, or, when nothing ran (it isn't trusted, say), on [[#Turning one on|its review]]. [[Guides/Troubleshooting|Troubleshooting]] lists the reasons and their fixes
- **Manage Updates…**, on its own between separators: opens [[#Updates]]. Under it, "v4.0.0 available" when a newer release is out, or "Updating to v4.0.0…" while one installs (the app restarts when it's done)
- **Automations ›**: click it to open [[#Automations]], or point at it for its submenu: **All Automations…**, which opens the same page, then each routine and hook with its icon and status ("Next: tomorrow 09:20", "Paused", "Waiting for events", "Running since 09:20", "digest failed"); a running one's dot pulses. Click one to open it, on its review when it needs turning on. It lists at most 10, those running or with a problem first; "And N more…" opens the rest
- **Notifications**: opens [[#Notifications]]
- **Settings**, **Quit** (the daemon stops too)

Everything the menu opens shows in [[#The window|the app's window]].

## The window
One window holds everything: a sidebar with **Automations** and **Notifications**, then **Setup**, **Settings** and **Updates**. Beside them, how many things are left to set up, and **New** when a newer release is out (**Updating** while one installs). The sidebar is always there. Clicking a routine, hook or stream opens it in the same window. The **‹** and **›** at the top left go back and forward through every screen you've shown since the window opened, across sections, as a browser does (hover one to see where it goes; dimmed when there's nowhere to go): ⌘[ and ⌘], your mouse's back and forward buttons, or a three-finger swipe (when swiping between pages is set to three fingers) do the same. What the menu or a notification opens shows in its own section: a routine, a hook or a stream under Automations, the window coming to the front, with **‹** back to the section's list. Close it any time; it opens again centred, with nothing to go back to.

## Updates
- **Install updates automatically** (on unless you turn it off): new releases install by themselves. The app checks every hour, and installs a newer release as soon as no routine or hook is running or waiting its turn, so it never cuts a run off; the app restarts, the window with it. A notification tells you afterwards ("Autonomator updated to 4.0.0"); click it to see what's new here. If one fails, the app turns yellow and says why, the version you had keeps working, and it's tried again the next day. Under the switch: why a newer release hasn't installed yet ("v4.0.0 installs automatically once nothing is running (standup is running)"), or why it can't here (a development build updates with `make install`, a Homebrew formula with `brew upgrade`)
- **Installed**: the version you have and its release notes, which need a connection (scroll them; links open in your browser), with **View on GitHub**
- **Check for Updates** asks GitHub now (the app also checks every hour by itself). A newer release shows with its notes and **Install Now**, which downloads it, checks it's genuine, installs it and restarts the app, in under a minute; otherwise it says you're up to date, or why it couldn't check (no network; for a private app, no GitHub access). While it checks or installs, the button shows it's working and can't be pressed again; an update installing shows what it's doing (downloading, checking it's genuine, installing) and the latest line of its output. Leave it or close the window any time: the update carries on. If it fails, Updates says why

`autono update status` says the same in a terminal, `autono update notes` shows the notes, and `autono settings set update.auto false` turns automatic updates off.

## Turning one on
A routine, a program or a hook that's off or not trusted has **Turn On…**: on its screen (in the header), beside it in Automations, and from the menu and the reasons. It opens one review: what it does, in a line; any warning (an LLM hook that can write acts on outside data); what it still needs before it works: each permission macOS hasn't allowed it yet (Input Monitoring "for its stream home-key", Notifications for a routine that lists `notify_me`) with **Grant…**, and each sign-in with **Sign In…** (it can be turned on before either); everything trusted with it, each once, with what uses it; what will still keep it from running afterwards, such as an automation it relies on that's paused; and **Details**, folded: what it can reach or runs and, for a hook whose stream isn't trusted yet, what its stream runs; for each app it needs that isn't trusted yet (named above), the scripts that start and stop it, with their checksums. One button, **Trust and Turn On** (just **Turn On** when it's trusted already), trusts it, and all that's listed with it, and turns it on, and only it. If the core refuses, the review says why and stays open.

**Grant…** has the app ask macOS, so its prompt names the app, and says what to do: answer the prompt, or switch the app on in System Settings. When macOS didn't ask (it was refused before, or can't be asked), it opens the page in System Settings where it's switched on; over a prompt it opens nothing, so the prompt and the review stay in front. Once it's allowed, the app's window comes back to the front (macOS gives the focus back to the app that was in front before, or leaves it in System Settings). The row turns allowed by itself once the app has checked again (within seconds); nothing needs closing and reopening. A permission macOS can't check (Full Disk Access, Automation), or one that isn't on this computer, isn't shown as needed.

A routine's, a program's, a hook's or a stream's screen shows what it needs too: a banner while something it needs keeps it from running (a permission, a sign-in, an app, its stream, a plugin that can't be reached, the config file), saying what, with **Grant…**, and every permission's state under **Permissions** in its Overview. A red-dot reason about a missing permission opens that screen.

## A routine's screen
- **Controls**: each says what it's doing once clicked ("Starting…", "Stopping…") until it shows, and the others wait meanwhile. **Run Now** (its arrow offers **Dry Run**, and **Run with Instructions…**: a box for extra instructions, for this run alone, with **Dry Run** and **Run**; a program's is **Run with Arguments…**), **Stop** while it runs or waits its turn, **Turn On…** while it's off or not trusted (see [[#Turning one on]]), else **Pause**, and **Delete…** under the `…` menu (its file, settings, trust and memories go; its run history stays)
- **Overview**: last and next run, why it can't be scheduled, its schedule with a days-and-time picker or custom cron (applied on **Save**), and what it can reach (tinted tools write)
- **Runs**: each run with its outcome, final text, writes and every tool call with what it returned (folded until opened); **Open Report** opens a readable report
- **Memories**: what this routine is told to remember; add and remove them
- **Settings**: its **Providers** first: the list it can run on, in order, saying which one it runs on. Reorder it, add or remove one, or open one to choose its model and effort; **Reset** brings back the file's own list. Then its other settings (timeout, folder, parameters, …)

A program's screen (see [[Guides/Writing a program|Writing a program]]) is the same, but:
- **Dry Run** says what it does with this program, under it in the arrow's menu: one that writes is passed `--dry-run`; one that doesn't runs as it is. Either way it needs trusting first: until it's trusted, neither **Run Now** nor **Dry Run** is offered
- **What it runs**, in place of what it can reach: the app's copy of its executable and its SHA-256 (the copy button copies all of it), whether it writes, its arguments, and its secrets, each with the variable it's passed as and whether it's stored. **Sign In…**, while one isn't, opens your browser to enter them
- **Runs**: each run's summary, exit code, whether it was a dry run, when it finished, and what it printed; past a limit, only its start and end are kept, and it says so
- **Settings**: fewer settings of its own (no provider, model or folder); then its `automation.yaml`, read-only (`autono automations update` changes it), with its description and data folder, where it works
- No **Memories**; **Delete…** removes its copy, settings, trust and secrets, and keeps its run history and data folder

What each of these means is in [[Guides/Routines|Routines]].

## Automations
Every routine and hook in one list, prompts and programs together, each with its icon (a clock or a bolt), its health, when it runs (a routine's schedule and next run; a hook's events, "When A meeting starts (from calendar)", the label its stream gives the event), whether it's off or not trusted, its last run and status; then every **stream**: how it runs (polled every 30s, or live), whether it's trusted or paused, the hooks listening, and why it's failing. A hook that needs turning on has **Turn On…** beside it. Click a hook or a stream to open it. Hooks and streams are added from a terminal ([[Guides/Writing a hook|Writing a hook]]).

## A hook's screen
A routine's screen (or a program's, for a program hook), but:
- **Fire…** in place of Run Now: one event as JSON, as its stream would print it (it starts with the type the hook acts on), and optionally extra instructions (a program hook's: arguments), with **Dry Run** and **Fire**, then how the run went. A program hook needs trusting even for a dry run; an LLM hook's dry run doesn't. A real fire shows in **Runs**
- **Turn On…** while it's off, or it or its stream isn't trusted: its review covers its stream, and its confirm trusts both and turns it on ([[#Turning one on]]); else **Pause**. No schedule and no next run
- **When it runs**: "When A meeting starts (from calendar)", with its stream's state when it's paused or failing; open it for its stream (click to open it), the event type, batches, staleness and rate
- **Runs**: each run's origin (`event`, `catch-up` when caught up, or `manual` when fired) and the events it ran for: type, time, stream and data, shown as plain text
- **Memories** for an LLM hook only; **Settings** has its own (on, staleness, timeout, rate; an LLM hook's providers, folder, …) and its file, read-only
- **Delete…** removes its copy, settings, trust and secrets, and keeps its run history

## A stream's screen
How it runs (its interval and timeout, when polled), when it last polled or started and last printed an event, as of when you opened it, and why it's failing; **Events it prints**: each event its file declares, by its label, with the hooks acting on it (one that declares none says to list them, without turning anything red); the hooks listening (click one to open it); what it runs (its executable and SHA-256, arguments, secrets with **Sign In…**), with **Trust** while it isn't trusted (turning on a hook that listens to it trusts it too, so this is rarely needed; its review, like a hook's, shows each app it needs that isn't trusted, with its scripts and their checksums, and trusts them with it); and its description file, read-only. A stream that can't open an app it needs says so, rather than its interval. **Pause** stops it (the hooks listening show that as their problem); **Delete…** keeps the hooks listening, which then hear nothing.

## Setup
What only you can set up, each a row with what's wrong and a button for it: a provider to run prompts on (**Set Up…** opens a list of every one this computer can use, with what the chosen one needs, its settings and which of the automations waiting for one can run on it; **Enable** turns one back on; **Sign In** signs in to it, and **Add Key…** stores its key), **Install** for plan usage, **Allow…** for a permission, **Sign In** for a sign-in (it opens your browser), and **Review and Trust…**, which opens the review of the routine or hook that needs it, where **Trust and Turn On** trusts it and what it needs. **Check Again** re-reads where setup stands. See [[Guides/Getting started#Set it up|Set it up]].

## Settings
**Start at login**, your **Providers**, your **Remotes** (folded to a line that says how many there are and what's wrong), then every app-wide setting, grouped (`history`, `notifications`, …), each with a control for its type and **Reset** to go back to the default. Changes apply at once. See [[Guides/Settings|Settings]].

**Providers** has a row for each one: how it is, how many automations use it, its usage, and a switch that disables it without losing its settings or key. Open a row for its usage limit or budget, its settings, its sign-in or key, and **Remove…**. **Add…** opens the same list as setup's **Set Up…**, and **Check** asks them all again. See [[Guides/Plugins and sign-ins#Providers|Providers]].

## Notifications
Every notification the app keeps, in one list: the ones waiting for you to acknowledge first, then the rest, newest first.
- **Where they come from**: **System** ones are the app's own: a routine, hook, stream or app that **turned red**, once each time it does, saying why, and once it **recovered** (turn these off with `runs.failure-notifications`), a catch-up's end, and an update installed (setup left unfinished is a line in the menu for each step and the red dot, not a notification). **Automations** ones are what routines, hooks and programs tell you (`notify_me`, `$PA_NOTIFY`). Each row's icon says which: a gear for the app, a clock for a routine, a bolt for a hook
- **Filters**: the pills at the top, **Needs acknowledgement**, **System** and **Automations**, show only those; click the chosen one again to see them all
- **A row**: its title, when, and the first two lines of its text (hover for all of it; one waiting for you is taller: four lines, and **Acknowledge** under them); right-click to copy its title or text. Clicking it does what clicking the notification does: its link (a pull request, in the app that opens such links), else the run, on its routine's or hook's screen (that screen, or a stream's, when it's about no run); an update's opens [[#Updates]]
- **Acknowledge**: on one a routine or hook asked you to acknowledge; it keeps the dot yellow until you do (red, while anything else is wrong). **Acknowledge All** when several wait: each listed one, on the remote it came from if it did. The notification itself has **Acknowledge** too (on Linux only where the desktop shows notification buttons). Opening one acknowledges it as well: clicking the notification, or its row here, opens what it's about, and it stops waiting. Closing it with its ✕, or its going away on its own, doesn't
- **Show More** at the bottom shows 50 more. The app keeps every one of the last 30 days (`notifications.retention-days` in [[Guides/Settings|Settings]]); ones waiting for you are kept until you acknowledge them

Each notification also shows on your desktop when it comes, and clicking it there does the same as here. macOS asks once whether the app may show notifications; until you allow it, they wait.

## The Linux tray
In a Linux desktop session the tray (autonomator-tray) shows the same icon and dot in the system tray: the dot dims and brightens while a routine runs. Its menu is the menu bar app's, except that a click on **Automations** only opens its submenu, where **All Automations…** opens the page; its notifications, and what a click on one opens, are the menu bar app's too. It starts at login. **Quit** stops it and the daemon, as on macOS, until you open the app again or log in again. The app is in your desktop's app menu (search for **Autonomator**): opening it starts the daemon and brings the tray back, or, while the tray runs, opens Setup or Settings as on macOS. The tray's log is `frontend.log` in the data folder (see [[Guides/Troubleshooting#Logs|Logs]]).

Its window is the menu bar app's ([[#The window]]), with the same sections and screens; what the tray opens shows in it, and the window comes to the front. Back and Forward are Alt+Left and Alt+Right; the mouse's back and forward buttons do nothing there. A routine's screen has the same controls and tabs (**Overview**, **Runs**, **Memories**, **Settings**), but no days-and-time picker: its schedule is its `schedule` setting, in cron, under **Settings**. A program's is the menu bar app's too; what **Dry Run** does with it is written under the controls. **Turn On…** opens its review above the tabs, and so does a hook's **Fire…** with its sample event; the permissions rows are the menu bar app's, and on Linux, where most permissions aren't checked, there are usually none, and a reason about a hook with no run opens its screen.

When the window can't open (no display, no OpenGL), the tray says why in an alert, and the tray's log has the details; everything the window does, `autono` does in a terminal.

On GNOME the tray needs the AppIndicator extension (Ubuntu has it on); see [[Guides/Getting started#On Linux|On Linux]].

## The tray on Windows
On Windows (experimental) the tray is the Linux one in the notification area, by the clock: the same icon and dot, menu, notifications and window. Windows 11 puts a new icon in the overflow (`^`): drag it onto the taskbar to keep it in sight. Its notifications are Windows' own; one waiting for you has an **Acknowledge** button, and a click opens what it's about (acknowledging it). **Autonomator** in the Start menu opens the app as the Linux app menu's entry does. Where the window can't open (no OpenGL), a screen opens as its command (the table above) in a terminal window. It starts at login, as the daemon does: Task Manager › Startup apps lists both. Its log is `frontend.log` in the data folder.
