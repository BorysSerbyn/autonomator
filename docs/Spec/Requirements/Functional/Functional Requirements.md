Back to [[Home]]. See also [[Spec/Requirements/Functional/Agentic Functional Requirements|Agentic Functional Requirements]], [[Spec/Requirements/Functional/Distribution|Distribution]], [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]].

What the app does for me. Commands, their flags and their output are in `--help` and `contracts/`; the files I write are explained by `autono guide`.

## Platforms
- **macOS, Linux, and Windows (experimental)**: the same CLI, daemon and automations on each. macOS has a menu bar app; Linux and Windows have a tray, with the same menu, notifications and window
- **Cores, desktops and servers**: a **core** is the engine, its daemon and the CLI. A **desktop** is a core with its UI; a **server** is a core without one, on Linux. A **remote** is another core mine connects to ([[#Remotes]])

## Automations
- **An automation** is a prompt or a program, and what sets it off: a schedule (a **routine**), a stream's events (a **hook**), or only me. They're one list, in one folder, with one set of commands, and share everything around a run
- **Files on my device**: the app ships with none. I add, change and delete them without an app update, from a file or a prompt's text, and by editing the file in place
- **Checked as they're added**: a prompt's servers must exist and offer its tools, when they can be asked. What's added starts paused and untrusted
- **Names are unique** across automations, streams and apps, so a command finds a thing by its name alone
- **Run now**: any routine can be run by hand, in the terminal or the background, as a dry run or for real. A hook is given a sample event instead
- **Something extra for one run** (`--extra`): a run by hand can be given instructions (a prompt) or arguments (a program) for that run alone. A prompt's come after it, under a line saying I added them and that they win where the two conflict. The run's record keeps them
- **Pause and resume**: one that's paused runs only by hand
- **Stop**: a run in progress, or waiting its turn, can be stopped; it's recorded as stopped, not failed
- **Deleting** one removes its settings, trust, secrets, memories and the notifications waiting on it, and keeps its run history and, for a program, its data folder. One with a run going or waiting, or catching up, isn't deleted until it's stopped
- **Schedule**: cron, in local time, changeable in settings without editing the file
- **Missed while asleep or off**: a routine runs when the computer is next fully awake, unless that's past its staleness; then it's recorded as missed. A Mac waking for maintenance doesn't count as awake
- **Sleep during a run**: a prompt's run cut off by sleep runs again from the start, once, if it changed nothing. A program that doesn't write does the same; one that writes never does
- **Turns**: prompts run one at a time unless one says it may run alongside others. A run waiting its turn shows as queued. Nothing ever overlaps itself
- **Awake**: the computer is kept from sleeping on its own while something runs
- **Changes take effect within about a second**: adding, editing, trusting, pausing, a setting, a permission I grant

### What a prompt can set
Each left out keeps the default.
- **Servers and tools**: the servers it uses and the tools it may call. It may use two accounts of one plugin; a tool both offer is named with its server
- **Timeout**, and **effort** (how hard the model thinks)
- **Folder**: where it works instead of an empty temporary folder, with that folder's own project instructions (`CLAUDE.md`, `AGENTS.md`)
- **Built-in tools**: which of the agent CLI's own tools it gets; none by default
- **Save session**: keep the agent's session, so I can resume it in that CLI
- **Parameters**: values that make a shared routine mine, asked for at install and changeable later
- **Platforms and backends** it works on

## Programs
- **An executable and a description file** saying what it runs, whether it writes, and what it needs. Both are copied into the app's folder, and the copy is what runs; updating it copies them again
- **What it runs with**: its secrets as environment variables, a fixed `PATH`, my home folder, the desktop session's display, and a data folder of its own to work in. Nothing else of the app's environment
- **A dry run** passes `--dry-run` to one that declares it writes; one that doesn't runs as it is. Either needs trust, since it runs the program
- **Its outcome** is its exit code: 0 is success. One line it writes to `$PA_RESULT` is the run's reason, and what it prints is kept, up to a limit
- **It can notify me**: a line per notification in `$PA_NOTIFY`, as [[#Notifications]] says. A bad line is noted without failing the run, and a dry run sends none
- **Never held back** by the run queue or the usage limit, which are for models
- **Ending it** ends everything it started. It gets time to stop cleanly, 5 seconds unless it asks for more

## Hooks
- **What it hears**: one stream, and one of the event types that stream declares, or all of them. It's said in words everywhere: "When End key pressed (from nav-keys)"
- **What its action gets**: a prompt gets the event, or every event that waited when it takes them in batches, marked as outside data; a program gets it as JSON on stdin
- **An event is acted on once**, even when its stream prints it again or the app restarts. One already older than the hook's staleness when it comes is dropped; one taken on and never run is recorded as missed
- **Floods and loops**: a hook starts at most its rate of runs an hour, and events past it are recorded as missed. One due more than three times its rate is paused, stays red, and says why, until I resume or pause it
- **Expecting events**: a hook can say when its events should come and how long to wait. If none came, it gets a `missed` event, once, so silence can turn it red. A time that passed while the computer slept or the daemon was down gets its wait again

## Streams
- **A stream prints events**: a program with a description file, polled for what's new or kept running. Several hooks can hear one. It runs only while something that's on hears it
- **It declares what it prints**, each event type with a label. A hook that asks for a type its stream doesn't declare isn't added, and one left asking for it has a problem. An event of an undeclared type is dropped, and the stream goes on. One that declares none may print any
- **Built in, with nothing to install, trust or pause**: `app-events`, what the app tells me and each change of its health; and `pings`. A stream of mine with the same name hides one
- **Pings**: a job of mine (a backup, a cron job) says it ran by requesting its hook's own secret URL, and says it failed with `?fail`. Only that hook hears it, and only while it's on and able to run. The app shows the URL and keeps it out of the hook's file. It works only on this machine; getting pings here from another is mine to set up
- **Pausing one** stops it, and the hooks on it are red until it's resumed. Its last error stays until it prints an event or I dismiss it

## Trust
- **Nothing runs for real that I haven't trusted**: a prompt with what it can reach, a program or a stream with its exact executable, a hook with what it acts on. A change to any of these takes the trust away until I review it again. A prompt's dry run needs none
- **One review, one yes**: it says what the thing can do, with its write tools apart from its read tools, and covers the streams and apps it depends on, each shown with what it runs. It warns when a hook that can write acts on outside data
- **Permissions are shown in the review but aren't part of trust**: the OS grants those

## Templates
- **Shareable automations, streams and apps**, in the repository's `templates/`, grouped by tag folders, some for a project's members. The app ships none and works with none. One that can't be read is skipped, saying why
- **Installing one** gives me a copy that's mine to edit, asks for its parameters, and brings the stream or apps it needs. One shipped as source is built first. Only those for this OS are offered unless I ask for all. One can state a version, shown beside what I installed from it
- **Updates to what I installed**: after an app update, one window lists each template that changed since I installed from it, with what changed, none ticked. Taking one replaces my copy, and says so when I edited it; one I leave isn't offered again until it changes again
- **Taking one keeps what's mine**: its name, settings, parameters, memories, and its trust, since ticking it trusts the new version. Claude can list the changes but not take them

## Plugins
- **A plugin is an MCP server I add**: remote, a local command, or a folder of mine. None is built in. It's tried first, and nothing is added if it doesn't work. Removing it forgets its credentials
- **Accounts**: a second account of a plugin that signs in is a plugin of its own, with its own name and credentials
- **Sign-ins** are done once and refreshed unattended. One that can't be refreshed, or that the server turns down, shows as signed out, names its server, and is fixed from the CLI or the UI

## Apps
Software outside the app that an automation or a stream depends on.
- **Installed and trusted once each**: a file naming three scripts, which say whether it's running, open it and quit it. They run only once I trust them. One that something needs, or holds closed, can't be deleted. An app that a build ships a template for is installed from it, already trusted, when something first needs it
- **Kept open**: the daemon opens a needed app that isn't running, and tries again every five minutes if it doesn't open, which is a problem until it does (`apps.keep-open` turns this off). A run opens what it needs first, and fails, saying why, when it can't. An app that's merely closed isn't a problem
- **Held closed**: a program can have an app quit while it runs, for work the app mustn't be open for. The app opens again after the last such run, if it was running before the first, and even if a run died. If it doesn't quit, the run fails and nothing is forced. If it can't be opened again, that's a problem until it can. A run that needs it waits, and a stream that needs it stops without turning red

## Permissions
- **Known before the first run**: what runs code (a plugin, a program, a stream) declares the OS permissions it needs. A prompt needs its plugins', and notifications if it uses `notify_me`. The app needs notifications itself, while its own are on
- **Checked by the daemon, as the app**, when it starts and every minute. One that isn't granted is a problem at once, on what needs it, which doesn't run. One that can't be checked is never taken for missing
- **Asking for one** has the OS show its prompt naming the app; when the OS won't ask, the app says where in the settings to turn it on
- **On Linux** only input monitoring is checked. Windows asks for none

## Model backend
- **One of four**, chosen by a setting: Claude Code on my Claude plan (`claude-code`), a model API with my key (`api`: Anthropic's, or any OpenAI-compatible one, hosted or my own), OpenAI's Codex CLI on my Codex sign-in (`codex`), or no model at all (`none`). OpenAI-compatible APIs and `codex` are experimental, and said to be where they're chosen
- **With `none`**, setup asks for no sign-in, templates offer only what needs no model, and a prompt can't be added or run. Choosing a backend later needs no reinstall
- **Which model**: prompts name Claude models. On another API they all run on the one model I set for it, unless one names a model of that API's
- **Usage limit**: runs on a schedule or an event don't start past a share of my Claude plan, or past the dollars I set for Anthropic's API. On any other backend there's no limit. While I'm over it the status is yellow; a run that comes due is recorded as skipped, with why, and turns its automation red. A run I start, or a catch-up, still runs, with a warning. `usage` shows where I stand
- **No dollar figure is ever worked out** for runs on a plan

## Runs
- **Outcomes**: success, failed, needs a sign-in, missed, skipped (over the usage limit, or its hook paused for running too often) and stopped
- **A failure in any step fails the run**: a write that didn't go through, a sign-in, a missing report. A run that lost something it depends on partway is red until the next run or until I dismiss it; nothing clears it by itself
- **Inspecting one**: how it ended and why, its inputs, every tool call with what came back (cut to a limit, secrets removed), what it wrote and its final text
- **Structured results**: a routine can declare the shape of its result, and history shows it as such
- **Kept** for a period and up to a number of runs per automation, both mine to set. One whose runs stand alone keeps every run in its catch-up window besides
- **Exporting logs**: a zip of an automation's latest runs, its file and the app's log lines about them, with credentials removed. It works for one that no longer loads or was deleted
- **Reporting a bug**: opens a new issue on the app's repository, filled in, for me to read and submit from my own account. Logs go along only if I attach them. An app with no such repository says who to send them to

## Occurrences and gaps
- **An occurrence** is one time an automation is due: a scheduled time while it's on, an event it got, or a time I backfilled
- **How its runs relate** (`each-run`), in its file or its settings: each run replaces the last (the default), or each stands on its own. In the first kind, the last run is all that counts
- **A gap**: for one whose runs stand alone, an occurrence no run succeeded at and I haven't dismissed, whatever the reason, within its catch-up window (14 days unless I change it). They count from when its runs were made to stand alone. Pausing, or changing its schedule, keeps those it has
- **Closed for good** by a run of that occurrence that succeeds, or by dismissing it. A later run doesn't reopen it
- **Gaps make it yellow**, saying how many and the oldest, and notify nothing: the failure behind each one did. A failed last run still makes it red
- **At most 1,000 are counted**, the newest, shown as "1000+"

## Catch-up and backfill
- **Catching up** runs the 20 oldest gaps, oldest first, one at a time, in the background, each as it would have run at its own time: a routine with that date, a hook with that event. Catching up again takes the next 20
- **A failure doesn't stop it**: that one stays a gap and the rest go on. Nothing is retried by itself. A restart or an update resumes it
- **Shown as it goes**, and stoppable: the run in progress ends and the rest stay gaps. One notification at the end says how many worked. Its runs never count as the automation's last run
- **Listed first**: a dry run, or the dialog in the app, lists what it would take
- **Backfilling** gives a routine occurrences it never had, by its schedule over past days or at times I name, and then catches up. It's the only way to run as of a past time. They stay gaps until each succeeds or is dismissed, however old
- **Only for routines and hooks whose runs stand alone**, and backfilling only for routines, since a hook's events aren't made up

## Servers
- **Runs without me**: no login, desktop session or display needed
- **Signing in without a browser there**: it prints an address I open anywhere, and takes back the address or code the sign-in ended on
- **Secrets in a file only I can read**; the health check says when it's open to others
- **Shows no notifications**: the desktops connected to it do
- **Managed in its own terminal**, with the same commands

## Remotes
- **Adding one**: a name and an SSH destination, as my own `ssh` takes it. It's checked before it's saved: reachable, the same app (or, unless I turn that off, another app on the same engine), and a compatible version. A host key SSH doesn't know, or that changed, is never accepted for me
- **Any macOS or Linux core can be one**, desktop or server. A Windows core can't, though a Windows desktop can add them. A core never shows its own remotes' things
- **Shown with mine**: its automations and streams are in the same pages, in a section under its name, and in the menu and the status, named `<remote>:<name>`. While it can't be reached, they show as last seen
- **From here I can** see its automations and their runs, run, dry-run, stop, pause, resume, catch up and fire them, export their logs, and acknowledge its notifications. The remote does each one, and a run goes on if my connection drops
- **Only on the remote**: adding, trusting, editing, deleting, sign-ins, settings, templates and plugins. The UI says so, and a remote's problem says its fix is done there
- **Its runs stay there**: history is asked for when I look, a page at a time
- **All of it goes through my daemon**: while it's down, nothing is shown of a remote or done on one
- **What a key may do**: adding a remote prints the `authorized_keys` line that limits a key to the connection, or to only reading. Even an unlimited connection can't add, trust, edit or read secrets

## The relay
`autono-relay` shows every core on my phone, and only reads.
- **An app of its own**: its own binary and install, on Linux. How it runs is mine to choose, and its releases carry examples (a container, a systemd unit)
- **Each core apart**, never pooled: its status, in its own words, its automations and their latest runs with each run's outcome, reason and result, never its tool calls, logs or files. One it can't reach is **offline**, not red, with when it was last seen
- **Live** within seconds while a page is open, and a web app I can add to my home screen
- **A graph per core**: the desktop's, made for a phone. It fills the screen and moves like a map, tapping a thing shows what it is and lights what it's joined to, and the legend is a row of chips that hide and show its groups
- **Notifications on my phone**: each core's own system notifications, once each, never what an automation sent; and its own when a core has been unreachable for 2 minutes, and when it's back. After an outage, the newest 10 and a count of the rest
- **Where they go**: browsers, by Web Push, and ntfy topics, added and removed on its page, with a test. Never to the relay's own machine or a cloud's metadata address
- **One relay pushes**: with several watching the same cores, `push: false` keeps the others quiet
- **A heartbeat** I can set is fetched only after a test I sent reached every target
- **Signing in**: one admin with a password. A device stays signed in for 30 days, or until I sign out or change the password
- **Updates itself** unless I turn that off, only to the latest release, checked when it's downloaded and again before it runs. One that dies within a minute isn't started again. When it can't update, it says why and how
- **Reached only from its own machine** until I give it another address, and it warns that HTTPS in front is mine to add

### The relay, kept harmless
- **Taken over, it can only read what it already shows**: it shares no process, files or user with a core, and reaches each one only over SSH
- **The cores enforce it**: each limits the relay's key to reading, and the relay refuses a core whose key could do more
- **It holds no core's secrets**, only its own key, password hashes and push targets, and needs to write only its own state

## Notifications
- **From an automation**: a prompt with the `notify_me` tool, or a program, can send me a title and a message, at most 20 a run. An urgent one gets through Do Not Disturb, where the OS allows it, and stays until I dismiss it
- **Clicking one** opens its link, or else the run that sent it, and nothing besides
- **To acknowledge**: one that asks for it waits until I acknowledge it, with its button, by opening it, or from the CLI. Dismissing it doesn't. The automation is yellow meanwhile, even while it's paused. At 20 waiting it's red, and can't ask for more until I acknowledge some
- **The app's own**, on by default: when something turns red, once, on what's broken and not on each thing that needs it; when what I was told of is well again; when a catch-up ends; when an update installs or fails. Nothing repeats while it stays red. What turned red while the daemon was stopped is told when it starts. What only setup can fix isn't told
- **Kept** for 30 days, or as long as I set, and until acknowledged. One keeps its ID when the app updates, so none I've already been shown is shown again
- **From remotes**: shown on every desktop connected, saying which remote. Acknowledging one anywhere acknowledges it everywhere. What was sent while a remote was out of reach is listed, not popped up

## Status
- **Red**: something is broken or can't work without me: a run failed, was missed, skipped or needs a sign-in; something it needs is missing, untrusted or failing; a file of mine can't be read; setup isn't finished; a remote can't be reached, runs an incompatible version or has no daemon running; the daemon isn't responding
- **Yellow**: nothing is broken, but something wants me: a notification to acknowledge, gaps, the usage limit reached, no backend chosen, an update that failed, or something the app couldn't check
- **Grey**: nothing is on, and nothing else needs me. A paused automation is grey, with its problems still listed on it
- **Green**: everything that's on is fine. Red wins over yellow, and yellow over grey and green
- **An automation is red as soon as something it needs is**, before any run fails
- **Pulsing**: something is running, mine or a remote's, whatever the colour
- **Remotes count**: a remote's red or yellow is mine too
- **Within seconds**: a change shows almost at once, and a remote out of reach within a minute
- **Of anything**: `status` gives the app's status, or one thing's, as a tree of what's below it, with each thing's problems and their fixes when I ask. `status --check` checks everything again first, and fails while anything is red

## UI
The app can be managed without a terminal, and everything the UI does is in the CLI too.
- **Menu**: the version, the status in words with each reason, updates, and up to 10 automations, mine and remotes', the running ones first, then those that need me. Each entry opens what it's about
- **One copy runs**: starting the app again never leaves two icons
- **Quit** stops the daemon too; opening the app starts it again. Both start at login unless I turn that off
- **One window**, with a sidebar (Automations, Notifications, Setup, Settings, Updates), and Back and Forward through everything shown since it opened. Nothing opens a second one, and one that can't open says why
- **Automations**: routines and hooks in one list, each with its health, what sets it off in words, whether it's on, and its last run; then the streams, with who hears each
- **An automation's screen**: its status and what keeps it from running, its schedule in words with a picker to change it (on macOS; elsewhere as cron) or what it acts on, what it can reach or run, its runs in full, its settings and memories, and everything I can do with it. A stream has a screen too
- **Turning one on** is one review and one confirm, which trusts it and what it depends on, and resumes it. The review offers the permissions and sign-ins it still lacks, and says plainly what would keep it from running. One that's only paused needs no review
- **Missed occurrences** are caught up or dismissed from one button, each way showing first what it will take
- **Notifications**: all of them, those waiting for me first, filtered by what needs acknowledging, the system's, or the automations'
- **Graph**: the app in the middle, what each thing needs on a ring further out, and each remote a centre of its own with its automations around it, and nothing else of it. Pointing at a thing lights its lines and says how it is; clicking opens it. A legend of five groups (Automation, Internal, External, Remote, Kindless) hides and shows each; Internal and Kindless start hidden, and hiding Remote hides each remote's automations with it. Hiding changes no colour, and what a hidden thing needs stays joined to what needs it. It zooms, moves, fits, and follows the status
- **Setup**: each thing left that only I can do, with a button that does it
- **Settings**: start at login, usage, remotes, and every app-wide setting
- **Updates**: the installed version and a newer one with their notes, automatic updates on or off, what an update is doing, and why one failed or waits
- **Copying**: any status, reason, error or output can be copied

## CLI
- **Every feature is a command**, with `--help`; a wrong subcommand is an error
- **One way to change any setting**, checked before it's saved and applied without a restart
- **The guide** (`guide`) explains, from the app itself and at its own version, how to write an automation, a stream, a plugin or an app, with examples that work
- **`automations check`** says whether one would run, without calling the model
- **`paths`** shows where everything is kept
