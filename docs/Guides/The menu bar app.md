Back to [[Home]]. See also [[Guides/Routines|Routines]], [[Guides/Writing a hook|Writing a hook]], [[Guides/Settings|Settings]], [[Guides/Troubleshooting|Troubleshooting]].

The menu bar app (autonomator-ui, macOS) starts at login. On Linux the tray takes its place: see [[#The Linux tray|The Linux tray]]; on Windows too: [[#The tray on Windows|The tray on Windows]]. It's an hourglass in the menu bar with a status dot, and one window for everything else; everything it does is also a `autono` command.

**Quit** stops the app: the menu bar app and the scheduler, so no routine runs until you open it again. Both start again at your next login, as before. **Opening the app** (**Autonomator** in `~/Applications`, Spotlight or Launchpad) starts the scheduler if it isn't running; opening it while it runs opens **Setup** while setup has steps left, else **Settings** (a click on one of its notifications opens only what it's about). In a terminal, `autono login-items stop` and `autono login-items start` do the same.

## The dot
| Dot | Means |
|---|---|
| Green | Every enabled routine is fine |
| Green, pulsing | A routine is running |
| Yellow | Nothing is wrong, but a notification waits for you to acknowledge it (anything red wins) |
| Grey | No routines are enabled |
| Red | Something needs you: a routine failed, was missed or skipped, needs a sign-in or can't be scheduled; setup isn't finished; or the scheduler isn't responding |

## The menu
- The version, then the status: "All good", or **why it's red**, one line per reason. While routines' notifications wait for you to acknowledge them, the first line is "Needs acknowledgement", with a yellow dot: click it for [[#Notifications]]. A run that failed, needs a sign-in, or was skipped or missed has a red dot before it. Hover a reason for the detail; click it to open its routine's (or hook's) screen on the run it's about, or, when nothing ran (it isn't trusted, say), on [[#Turning one on|its review]]. [[Guides/Troubleshooting|Troubleshooting]] lists the reasons and their fixes
- **Finish Setup (N to do)…** while setup has steps left (it's the status line then): opens [[#Setup]], where what's left is done in turn, turning on each routine, program or hook that needs it one after another
- **Manage Updates…**, on its own between separators: opens [[#Updates]]. Under it, "v4.0.0 available" when a newer release is out, or "Updating to v4.0.0…" while one installs (the app restarts when it's done)
- **Routines ›**: **All Routines…**, then each routine with its status ("Next: tomorrow 09:20", "Paused", "Running since 09:20", "digest failed"); a running one's dot pulses. Click one to open it, on its review when it needs turning on. It lists at most 10, those running or with a problem first; "And N more…" opens the rest
- **Hooks ›**, while there are hooks: **All Hooks…**, then each hook with its status ("Waiting for events", "Running since 09:30", "open-meet can't run"), at most 10 as Routines › lists them. Click one to open it, on its review when it needs turning on. Hooks never show under Routines ›
- **Notifications**, with how many wait for you to acknowledge ("Notifications (2)"): opens [[#Notifications]]
- **Settings**, **Quit** (the scheduler stops too)

Everything the menu opens shows in [[#The window|the app's window]].

## The window
One window holds everything: a sidebar with **Routines**, **Hooks** and **Notifications**, then **Setup**, **Settings** and **Updates**. Beside them, how many notifications wait for you, how many setup steps are left, and **New** when a newer release is out (**Updating** while one installs). The sidebar is always there. Clicking a routine, hook or stream opens it in the same window. The **‹** and **›** at the top left go back and forward through every screen you've shown since the window opened, across sections, as a browser does (hover one to see where it goes; dimmed when there's nowhere to go): ⌘[ and ⌘], your mouse's back and forward buttons, or a three-finger swipe (when swiping between pages is set to three fingers) do the same. What the menu or a notification opens shows in its own section: a routine under Routines, a hook or a stream under Hooks, the window coming to the front, with **‹** back to the section's list. Close it any time; it opens again centred, with nothing to go back to.

## Updates
- **Install updates automatically** (on unless you turn it off): new releases install by themselves. The app checks every hour, and installs a newer release as soon as no routine or hook is running, so it never cuts a run off; the app restarts, the window with it. A notification tells you afterwards ("Autonomator updated to 4.0.0"); click it to see what's new here. If one fails, a notification says why, the version you had keeps working, and it's tried again the next day. Under the switch: why a newer release hasn't installed yet ("v4.0.0 installs automatically once nothing is running (standup is running)"), or why it can't here (a development build updates with `make install`, a Homebrew formula with `brew upgrade`)
- **Installed**: the version you have and its release notes (scroll them; links open in your browser), with **View on GitHub**
- **Check for Updates** asks GitHub now (the app also checks every hour by itself). A newer release shows with its notes and **Install Now**, which downloads it, checks it's genuine, installs it and restarts the app, in under a minute; otherwise it says you're up to date, or why it couldn't check (no network; for a private app, no GitHub access). While it checks or installs, the button shows it's working and can't be pressed again; an update installing shows what it's doing (downloading, checking it's genuine, installing) and the latest line of its output. Leave it or close the window any time: the update carries on. If it fails, Updates says why

`autono update status` says the same in a terminal, `autono update notes` shows the notes, and `autono settings set update.auto false` turns automatic updates off.

## Routines
Every routine with its health, schedule in words, last run and status, and **Turn On…** beside one that needs turning on. Click a routine to open it.

## Turning one on
A routine, a program or a hook that's off or not trusted has **Turn On…**: on its screen (in the header), beside it in Routines and Hooks, and from the menu and the reasons. It opens one review: what it does, in a line; any warning (an LLM hook that can write acts on outside data); what it still needs before it works: each permission macOS hasn't allowed it yet (Input Monitoring "for its stream home-key", Notifications "for the notify plugin") with **Grant…**, and each sign-in with **Sign In…** (it can be turned on before either; the review says it won't run until they're allowed); and **Details**, folded: what it can reach or runs and, for a hook whose stream isn't trusted yet, what its stream runs; for each app it needs that isn't trusted yet (named above), the scripts that start and stop it, with their checksums. One button, **Trust and Turn On** (just **Turn On** when it's trusted already), trusts it, and those streams and apps with it, and turns it on. If the core refuses, the review says why and stays open.

**Grant…** has the app ask macOS, so its prompt names the app, and says what to do: answer the prompt, or switch the app on in System Settings. When macOS didn't ask (it was refused before, or can't be asked), it opens the page in System Settings where it's switched on; over a prompt it opens nothing, so the prompt and the review stay in front. Once it's allowed, the app's window comes back to the front (macOS gives the focus back to the app that was in front before, or leaves it in System Settings). The row turns allowed by itself once the app has checked again (within seconds); nothing needs closing and reopening. A permission macOS can't check (Full Disk Access, Automation), or one that isn't on this computer, isn't shown as needed.

A routine's, a program's, a hook's or a stream's screen shows what it needs too: a banner while a permission isn't allowed (it won't run until it is), with **Grant…**, and every permission's state under **Permissions** in its Overview. A red-dot reason about a missing permission opens that screen.

## A routine's screen
- **Controls**: each says what it's doing once clicked ("Starting…", "Stopping…") until it shows, and the others wait meanwhile. **Run Now** (its arrow offers **Dry Run**), **Stop** while it runs or waits its turn, **Turn On…** while it's off or not trusted (see [[#Turning one on]]), else **Pause**, and **Delete…** under the `…` menu (its file, settings, trust and memories go; its run history stays)
- **Overview**: last and next run, why it can't be scheduled, its schedule with a days-and-time picker or custom cron (applied on **Save**), and what it can reach (tinted tools write)
- **Runs**: each run with its outcome, final text, writes and every tool call with what it returned (folded until opened); **Open Report** opens a readable report
- **Memories**: what this routine is told to remember; add and remove them
- **Settings**: its own settings (timeout, effort, folder, parameters, …)

A program's screen (see [[Guides/Writing a program|Writing a program]]) is the same, but:
- **Dry Run** says what it does with this program, under it in the arrow's menu: one that writes is passed `--dry-run`; one that doesn't runs as it is. Either way it needs trusting first: until it's trusted, neither **Run Now** nor **Dry Run** is offered
- **What it runs**, in place of what it can reach: the app's copy of its executable and its SHA-256 (the copy button copies all of it), whether it writes, its arguments, and its secrets, each with the variable it's passed as and whether it's stored. **Sign In…**, while one isn't, opens your browser to enter them
- **Runs**: each run's summary, exit code, whether it was a dry run, when it finished, and what it printed; past a limit, only its start and end are kept, and it says so
- **Settings**: fewer settings of its own (no model, effort or folder); then its `routine.yaml`, read-only (`autono routines update` changes it), with its description and data folder, where it works
- No **Memories**; **Delete…** removes its copy, settings, trust and secrets, and keeps its run history and data folder

What each of these means is in [[Guides/Routines|Routines]].

## Hooks
Every hook, prompts and programs together, with its health, when it runs ("When A meeting starts (from calendar)", the label its stream gives the event), whether it's off or not trusted, its last run and status; then every **stream**: how it runs (polled every 30s, or live), whether it's trusted or paused, the hooks listening, and why it's failing. A hook that needs turning on has **Turn On…** beside it. Click a hook or a stream to open it. Hooks and streams are added from a terminal ([[Guides/Writing a hook|Writing a hook]]).

## A hook's screen
A routine's screen (or a program's, for a program hook), but:
- **Fire…** in place of Run Now: one event as JSON, as its stream would print it (it starts with the type the hook acts on), with **Dry Run** and **Fire**, then how the run went. A program hook needs trusting even for a dry run; an LLM hook's dry run doesn't. A real fire shows in **Runs**
- **Turn On…** while it's off, or it or its stream isn't trusted: its review covers its stream, and its confirm trusts both and turns it on ([[#Turning one on]]); else **Pause**. No schedule and no next run
- **When it runs**: "When A meeting starts (from calendar)", with its stream's state when it's paused or failing; open it for its stream (click to open it), the event type, batches, staleness and rate
- **Runs**: each run's origin (`event`, `catch-up` when caught up, or `manual` when fired) and the events it ran for: type, time, stream and data, shown as plain text
- **Memories** for an LLM hook only; **Settings** has its own (on, staleness, timeout, rate; an LLM hook's effort, folder, …) and its file, read-only
- **Delete…** removes its copy, settings, trust and secrets, and keeps its run history

## A stream's screen
How it runs (its interval and timeout, when polled), when it last polled or started and last printed an event, and why it's failing; **Events it prints**: each event its file declares, by its label, with the hooks acting on it (one that declares none says to list them, without turning anything red); the hooks listening (click one to open it); what it runs (its executable and SHA-256, arguments, secrets with **Sign In…**), with **Trust** while it isn't trusted (turning on a hook that listens to it trusts it too, so this is rarely needed; its review, like a hook's, shows each app it needs that isn't trusted, with its scripts and their checksums, and trusts them with it); and its description file, read-only. A stream that can't open an app it needs says so, rather than its interval. **Pause** stops it (the hooks listening show that as their problem); **Delete…** keeps the hooks listening, which then hear nothing.

## Setup
Setup's steps, grouped: **Templates** (tick templates, fill in their parameters, **Install Selected**), **Model backend** (pick one; on `api`, its URL and model appear under the choice, and **Enter API Key…** stores the key for that URL's API: keep Anthropic's, or type e.g. Ollama's `http://localhost:11434/v1` and the model, e.g. `qwen3:8b`), **Plan usage** (**Set Up**), **Claude Code** (connected as soon as Setup shows it; **Connect** tries again), **Routines to fix** (**Open <routine>…**), **Apps to keep running** (**Open**, **Install**, or **Review and Trust…**, which shows the app's scripts and their checksums before it trusts it), **Permissions** (**Allow…**), **Sign-ins** (**Sign In…** opens your browser), **Turn on routines** (each one's review, as [[#Turning one on]] shows it, then **Trust and Turn On**: it's trusted and runs on its schedule). **Check Again** re-reads where setup stands. See [[Guides/Getting started#Set it up|Set it up]].

## Settings
**Start at login**, the **LLM usage** card, then every app-wide setting as a tree (`llm` › `budget` › …), each with a control for its type and **Reset** to go back to the default. Changes apply at once. See [[Guides/Settings|Settings]].

## Notifications
Every notification the app keeps, in one list: the ones waiting for you to acknowledge first, then the rest, newest first.
- **Where they come from**: **System** ones are the app's own: a routine, hook or stream that **turned red**, once each time it does, saying why (turn these off with `runs.failure-notifications`), updates installed or failed, and setup left unfinished (at login, and when something new needs setting up, such as a routine to turn on). **Routines & hooks** ones are what routines, hooks and programs tell you (`notify_me`, `$PA_NOTIFY`). Each row's icon says which: a gear for the app, a clock for a routine, a bolt for a hook
- **Filters**: the pills at the top, **Needs acknowledgement**, **System** and **Routines & hooks**, show only those; click the chosen one again to see them all
- **A row**: its title, when, and the first two lines of its text (hover for all of it; one waiting for you is taller: four lines, and **Acknowledge** under them); right-click to copy its title or text. Clicking it does what clicking the notification does: its link (a pull request, in the app that opens such links), else the run, on its routine's or hook's screen (that screen, or a stream's, when it's about no run); an update's opens [[#Updates]], and setup's opens Setup
- **Acknowledge**: on one a routine or hook asked you to acknowledge; it keeps the dot yellow until you do (red, while anything else is wrong). **Acknowledge All** when several wait. The notification itself has **Acknowledge** too (on Linux, where the desktop shows notification buttons). Opening one acknowledges it as well: clicking the notification, or its row here, opens what it's about, and it stops waiting. Closing it with its ✕, or its going away on its own, doesn't
- **Show More** at the bottom shows 50 more. The app keeps the newest 200, up to 30 days (`notifications.max-kept` and `notifications.retention-days` in [[Guides/Settings|Settings]]); ones waiting for you are kept until you acknowledge them

Each notification also shows on your desktop when it comes, and clicking it there does the same as here. macOS asks once whether the app may show notifications; until you allow it, they wait.

## The Linux tray
In a Linux desktop session the tray (autonomator-tray) shows the same icon and dot in the system tray: the dot dims and brightens while a routine runs. Its menu is the menu bar app's, and so are its notifications and what a click on one opens. It starts at login. **Quit** stops it and the scheduler, as on macOS, until you open the app again or log in again. The app is in your desktop's app menu (search for **Autonomator**): opening it starts the scheduler and brings the tray back, or, while the tray runs, opens Setup or Settings as on macOS. The tray's log is `frontend.log` in the data folder (see [[Guides/Troubleshooting#Logs|Logs]]).

Its window is the menu bar app's ([[#The window]]), with the same sections and screens; what the tray opens shows in it, and the window comes to the front. Back and Forward are Alt+Left and Alt+Right; the mouse's back and forward buttons do nothing there. A routine's screen has the same controls and tabs (**Overview**, **Runs**, **Memories**, **Settings**), but no days-and-time picker: its schedule is its `schedule` setting, in cron, under **Settings**. A program's is the menu bar app's too; what **Dry Run** does with it is written under the controls. **Turn On…** opens its review above the tabs, and so does a hook's **Fire…** with its sample event; the permissions rows are the menu bar app's, and on Linux, where most permissions aren't checked, there are usually none, and a reason about a hook with no run opens its screen.

A screen opens in your terminal instead (`$TERMINAL`, else the first of `xdg-terminal-exec`, `x-terminal-emulator`, `ptyxis`, `kgx`, `gnome-terminal`, `konsole`, `xfce4-terminal` and `xterm`, kept open until you press Enter) when the window can't open: no display, no OpenGL, or a package built without the windows app. The tray's log says why:

| Screen | Runs |
|---|---|
| Setup | `autono setup` |
| Settings | `autono settings list --scope app` |
| Routines | `autono routines list` |
| A routine | `autono routines show <routine>` (on its review: `autono routines trust <routine> --resume`; on a run: `autono runs show <run>`) |
| Hooks | `autono hooks list` |
| Notifications | `autono notifications list` |
| A hook | `autono hooks show <hook>` (on its review: `autono hooks trust <hook> --resume`; on a run: `autono runs show <run>`) |
| A stream | `autono streams show <stream>` |
| Updates | `autono update --ask` |

On GNOME the tray needs the AppIndicator extension (Ubuntu has it on); see [[Guides/Getting started#On Linux|On Linux]].

## The tray on Windows
On Windows (experimental) the tray is the Linux one in the notification area, by the clock: the same icon and dot, menu, notifications and window. Windows 11 puts a new icon in the overflow (`^`): drag it onto the taskbar to keep it in sight. Its notifications are Windows' own; one waiting for you has an **Acknowledge** button, and a click opens what it's about (acknowledging it). **Autonomator** in the Start menu opens the app as the Linux app menu's entry does. Where the window can't open (no OpenGL), a screen opens as its command (the table above) in a terminal window. It starts at login, as the scheduler does: Task Manager › Startup apps lists both. Its log is `frontend.log` in the data folder.
