Back to [[Home]]. See also [[Spec/Requirements/Functional/Agentic Functional Requirements|Agentic Functional Requirements]], [[Spec/Requirements/Functional/Distribution|Distribution]], [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]].

What the app does for me. Its words are in the [[Glossary]]. Commands, their flags and their output are in `--help` and `contracts/`, and the files I write are explained by `autono guide`.

## Platforms
- **macOS, Linux and Windows**: the same CLI, daemon and automations on each. macOS has a menu bar app; Linux and Windows have a tray, with the same menu, notifications and window. Windows is experimental
- **Servers and relays** are Linux only

## Automations
- **One list**: routines and hooks, prompts and programs, are in one list and one folder, with one set of commands, and share everything around a run
- **Files on my device**: I add, change and delete them without an app update, from a file or a prompt's text, and by editing the file in place
- **Checked as they're added**: a prompt's servers must exist and offer its tools, when they can be asked. What's added starts paused and untrusted, whether by a command or as a file put in the folder
- **A file I take out of the folder** takes its automation off the list, and what the app holds for it (my trust, a pause, its settings and memories) is kept for 90 days: put back in that time, it's as it was. Added again by a command, it starts paused; one I deleted by command starts again paused and untrusted
- **A folder that can't be read** is a problem on the app, and what was in it stays as it was until it can be read again
- **Names are unique** across automations, streams and apps, so a command finds a thing by its name alone
- **Relying on others**: an automation can name the automations it relies on. While one of them is red, paused or not installed, or has failed and not succeeded since, it's red too and doesn't run, by hand and as a dry run included; yellow doesn't stop it, nor does its own red. What comes due meanwhile is missed, and runs once that's over ([[#Status]]). Automations that rely on each other in a circle are red until I break it
- **Run now**: any routine can be run by hand, in the terminal or the background, as a dry run or for real. A hook is given a sample event instead
- **Something extra for one run** (`--extra`): a run by hand can be given instructions (a prompt) or arguments (a program) for that run alone. A prompt's come after it, under a line saying I added them and that they win where the two conflict. The run's record keeps them
- **Pause and resume**: one that's paused runs only by hand, and holds back what relies on it. What comes while it's paused never runs, and is no gap: it hears only what happens while it's on
- **Stop**: a run in progress, or waiting its turn, can be stopped; it's recorded as stopped, not failed
- **Deleting** one removes its settings, trust, secrets, memories and the notifications waiting on it, and keeps its run history and, for a program, its data folder. One with a run going or waiting, or catching up, isn't deleted until it's stopped; nor is one that others rely on, or whose secrets the keychain won't let go, which stays as it was
- **Its schedule** can be changed in settings, without editing the file
- **Missed while asleep or off**: a routine runs when the computer is next fully awake, unless that's past its staleness; then it's recorded as missed. A time that was waiting for its turn when the daemon stopped goes the same way, and one that can't run any more says why. A Mac waking for maintenance doesn't count as awake
- **Sleep during a run**: a prompt's run cut off by sleep runs again from the start, once, if it changed nothing. A program that doesn't write does the same; one that writes never does
- **Turns**: prompts run one at a time unless one says it may run alongside others. A run waiting its turn shows as queued. Nothing ever overlaps itself
- **Nothing runs without a trace**: while a run can't be written to the history (a full disk, say), none starts. One I start by hand is refused, with the reason
- **Awake**: the computer is kept from sleeping on its own while something runs
- **Changes take effect within seconds**, with no restart: adding, editing a file, trusting, pausing, a setting, a permission I grant
- **A change during a run**: the run goes on with the version it started with, and its row says it's on the version before my edit. A run waiting its turn takes the latest. If I delete the file by hand, the row stays, saying so, with only stop, logs and report, until the run ends

### What a prompt can set
Each left out keeps the default.
- **Servers and tools**: the servers it uses and the tools it may call, two accounts of one plugin included
- **Providers**: the ones it can run on, in order of preference, each with a model and an effort (how hard the model thinks) of its own
- **Timeout**
- **Folder**: where it works instead of an empty temporary folder, with that folder's own project instructions (`CLAUDE.md`, `AGENTS.md`)
- **Built-in tools**: which of the agent CLI's own tools it gets; none by default
- **Save session**: keep the agent's session, so I can resume it in that CLI
- **Parameters**: values that make a shared routine mine, asked for at install and changeable later
- **Platforms** it works on

## Programs
- **An executable of mine**, with a file saying what it runs, whether it writes, and what it needs. The app runs its own copy of both; updating it copies them again
- **It has a data folder of its own**, its secrets, and none of the app's environment. It gives its outcome and its reason, and can notify me, as [[Spec/Requirements/Technical/Technical Requirements#Running a program|Running a program]] says
- **Never held back** by the run queue or the usage limit, which are for models

## Hooks
- **What it hears**: one stream, and one of the event types that stream declares, or all of them. It's said in words everywhere: "When End key pressed (from nav-keys)"
- **What its action gets**: a prompt gets the event, or every event that waited when it takes them in batches; a program gets the event
- **An event is acted on once**, even when its stream prints it again or the app restarts. One already older than the hook's staleness when it comes is dropped; one taken on and never run is recorded as missed. One still waiting for its turn when the daemon stops is lost, and is recorded as not run unless the daemon was killed
- **Floods and loops**: a hook starts at most its rate of runs an hour, and events past it are recorded as missed. One due more than three times its rate is paused, stays red, and says why, until I resume or pause it
- **Expecting events**: a hook can say when its events should come and how long to wait. If none came, it gets a `missed` event, once, so silence can turn it red. After the computer slept or the daemon started, it gets its wait again

## Streams
- **A stream prints events**: a program with a description file, polled for what's new or kept running. Several hooks can hear one. It runs only while something that's on hears it
- **It declares what it prints**, each event type with a label. A hook that asks for a type its stream doesn't declare isn't added, and one left asking for it has a problem. An event of an undeclared type is dropped, and the stream goes on. One that declares none may print any
- **Built in, with nothing to install, trust or pause**: `app-events`, what the app tells me and each change of its health, from when a hook first hears it; and `pings`. A stream of mine with the same name hides one
- **Pings**: a job of mine (a backup, a cron job) says it ran by requesting its hook's own secret URL, and says it failed with `?fail`. Only that hook hears it, and only while it's on and able to run. The app shows the URL and keeps it out of the hook's file. It works only on this machine; getting pings here from another is mine to set up
- **Pausing one** stops it, and it and the hooks on it are red until it's resumed. Its last error stays until it prints an event or I dismiss it

## Trust
- **Nothing runs for real that I haven't trusted**: a prompt with its servers, its tools, the built-in ones included, the values it fixes for them, and its folder; a program or a stream with its exact files, checked each time it starts; a plugin with its file and the code that names; a dataset with its file and its conversion script; a hook with what it acts on too. A change to any of these takes the trust away until I review it again. A change to a prompt's words, schedule, model or other settings doesn't
- **Dry runs**: a prompt's needs no trust; a program's does, since it runs the program
- **One review, one yes**: it says what the thing can do, with its write tools apart from its read tools, and covers the streams, apps, datasets and automations it depends on, and its plugins not yet trusted, each shown with what it runs. It turns on the one I chose, and names what's paused below it, which one more button turns on too. It warns when a hook that can write acts on outside data
- **A plugin I add by command is trusted as it's added**, since adding it runs it. One I put there by hand waits for my yes, and until then nothing of it runs, its check included. A change to a plugin takes the trust from its accounts too
- **Permissions are shown in the review but aren't part of trust**: the OS grants those

## Templates
- **Shareable automations, streams, apps, plugins and datasets**, in the repository's `templates/`, some for a project's members. The app works with none. One that can't be read is skipped, saying why
- **Installing one** gives me a copy that's mine to edit, asks for its parameters, and brings everything it needs, other automations included, none of it trusted yet. What's already there under a name it needs is kept, and one that fails is undone whole. Only those for this OS are offered unless I ask for all. One can state a version, shown beside what I installed from it
- **Updates to what I installed**: after an app update, one window lists each template that changed since I installed from it, with what changed, none ticked. Taking one replaces my copy, and says so when I edited it, along with what it needs that changed or is new; one I leave isn't offered again until it changes again
- **Taking one keeps what's mine**: its name, settings, parameters, memories, and its trust, since ticking it trusts the new version. Claude can list the changes but not take them

## Plugins
- **A plugin is an MCP server I add**: remote, a local command, or a folder of mine. It's tried first, and nothing is added if it doesn't work. One that comes with a template is added untried, and untrusted. Removing it forgets its credentials
- **Each is a folder of its own**: one I put there is picked up, an edit is taken in, and one I take out is removed. A mistake in one is that plugin's alone
- **Accounts**: a second account of a plugin has its own name and credentials
- **A prompt can fix a value for its plugin**, such as the one project it's about: the model isn't asked for it and can't change it, on any backend. Such a prompt can't have built-in tools that reach files or commands
- **Sign-ins** are done once and refreshed unattended. One that can't be refreshed, or that the server turns down, shows as signed out, names its server, and is fixed from the CLI or the UI

## Apps
- **Installed and trusted once each**: its scripts run only once I trust them. One that something needs, or holds closed, can't be deleted. An app that a build ships a template for is installed from it, already trusted, when something first needs it
- **Kept open**: the daemon opens an app that isn't running as soon as something that's on needs it, and tries again every five minutes if it doesn't open, which is a problem until it does (`apps.keep-open` turns this off). A command that turns on what needs the app returns once that's been tried, and succeeds either way. A run opens what it needs first, waiting up to 20 seconds for each, and fails, saying why, when one doesn't open. An app that's merely closed isn't a problem, unless it serves a provider: then it's kept open whatever that setting says
- **Held closed**: a program can have an app quit while it runs, for work the app mustn't be open for. The app opens again after the last such run, if it was seen running before the first, and even if a run died. One opened less than 30 seconds before may not have been seen yet, and then stays closed. If it doesn't quit, the run fails and nothing is forced. If it can't be opened again, that's a problem until it can. A run that needs it waits, and a stream that needs it stops without turning red

## Datasets
- **A dataset is files that automations share**. I say which kinds of file it keeps, the format of each, and how long it's kept. It's optional: an automation can keep its data some other way
- **Four operations, for whoever uses it**: list, read, write and delete one file. A write that doesn't fit is refused, saying why, whoever makes it
- **A program uses one directly, a prompt only through a plugin of mine**, which has its own tools and instructions. The app gives a prompt no tools for it
- **It deletes a file once its time is over**, counted from when it was last written, wherever in the dataset it lies
- **A new version can bring a script that converts what's there**, once I trust it. What uses the dataset waits until that's done. The files as they were are kept for 30 days, and a script that fails changes nothing
- **What got in some other way and doesn't fit is set aside**: the dataset is yellow, and works. It's deleted when its time is over, or stays until I remove it if its kind can't be told. Rules I change without a new version move nothing: the dataset is red until they fit what's there
- **One that's missing, broken, untrusted, not converted or can't be written to** is red, and what uses it doesn't run. One that only can't be written to can still be read
- **Updating or removing one never deletes what's in it**, and one still in use isn't removed. Once it's removed, nothing deletes its files when their time is over

## Permissions
- **Known before the first run**: what runs code (a plugin, a program, a stream) declares the OS permissions it needs. A prompt needs its plugins', and notifications if it uses `notify_me`. The app needs notifications itself, while its own are on
- **Checked by the daemon, as the app**, when it starts and every minute. One that isn't granted is a problem at once, a single one however many things need it, and what needs it is red and doesn't run. One that can't be checked is never taken for missing
- **Asking for one** has the OS show its prompt naming the app; when the OS won't ask, the app says where in the settings to turn it on
- **On Linux** only input monitoring is checked. Windows asks for none

## Model backend
- **Providers**: what I've set up to run prompts, each a file with a name: Claude Code on my Claude plan (`claude-code`), OpenAI's Codex CLI on my Codex sign-in (`codex`), and any number of model APIs, Anthropic's or any OpenAI-compatible one, hosted or my own. Adding one never changes another. OpenAI-compatible APIs and `codex` are experimental, and said to be where they're chosen
- **Each prompt says which it can run on**, in order of preference, and runs on the first that's set up and enabled. There's no default, and it doesn't move to another because that one has a problem or is past its limit. When none can be used, that's a problem of the prompt's, and it doesn't run
- **I can replace a prompt's list** with my own, models and efforts included, and go back to its author's
- **One I disable** can't be used, and keeps its file and key
- **One with a problem** is red if the problem would keep an automation from using it, and yellow if it wouldn't, whether or not anything uses it. Disabling it silences it
- **An app can serve it**: a model server on my machine can be an app the provider needs, kept open while that provider is enabled. The provider is red as soon as it closes, and well again once it's back
- **Apple Intelligence** runs my prompts through apfel, a third-party server, as such an app. On a Mac that can have it, setup offers it, and installs and adds apfel if I agree
- **Every prompt relies on it**, as on anything else it needs: its provider's problems are each prompt's too
- **With no provider enabled, or none that my prompts can run on**, that's to set up, and they don't run until there is one. It's said once for all the prompts that nothing set up can run, and once for each disabled provider that others would run on
- **A machine that only runs programs** can say it needs no provider, in the installer or the CLI. Then having none isn't a problem, templates offer only what needs no model, and a prompt can't be added. Adding or enabling one later needs no reinstall
- **Which model**: the one the prompt's list names for that provider, or else the provider's own. A family, such as `sonnet`, is the newest model of it the provider offers, so a new release needs no change; an exact name keeps to that one. History says which model a run used. `codex` takes only exact names
- **Usage limit**: each provider has its own, and only what runs on it is held back. Runs on a schedule or an event don't start past a share of my Claude plan, or past the dollars I set for Anthropic's API. On any other provider there's no limit, and a run that hits Codex's own fails, saying so. While I'm over it the status is yellow; a run that comes due is recorded as skipped, with why, and turns its automation red. A run I start, or a catch-up, still runs, with a warning. `usage` shows where I stand
- **No dollar figure is ever worked out** for runs on a plan

## Runs
- **Outcomes**: success, failed, needs a sign-in, missed, skipped (over the usage limit, or its hook paused for running too often) and stopped
- **What decides a prompt's outcome**, strongest first: the backend failed or the run timed out; a sign-in failed; a write's last try failed, whatever the model says; then the model's own report. No report is a failure, unless the model's context is too small to ask it: then the app's own checks decide, and history says it wasn't asked
- **A run that lost something it depends on partway** is red until a later run succeeds or until I dismiss it; nothing clears it by itself
- **Inspecting one**: how it ended and why, its inputs, every tool call with what came back, what it wrote and its final text
- **Structured results**: a routine can declare the shape of its result, and history shows it as such
- **Kept** for 90 days, and 10,000 runs an automation, unless I change either. One whose runs stand alone keeps every run in its catch-up window besides
- **Exporting logs**: a zip of an automation's latest runs, its file and the app's log lines about them, with credentials removed. It works for one that no longer loads or was deleted
- **Reporting a bug**: opens a new issue on the app's repository, filled in, for me to read and submit from my own account. Logs go along only if I attach them. An app with no such repository says who to send them to

## Occurrences and gaps
- **How its runs relate** (`each-run`), in its file or its settings: each run replaces the last (the default), or each stands on its own. In the first kind, the last run is all that counts
- **What counts as a gap**: whatever the reason no run succeeded, within the catch-up window (14 days unless I change it), and since its runs were made to stand alone. Pausing, or changing its schedule, keeps those it has
- **Closed for good** by a run of that occurrence that succeeds, or by dismissing it. A later run doesn't reopen it
- **Gaps make it yellow**, saying how many and the oldest, and notify nothing: the failure behind each one did. A failed last run still makes it red
- **At most 1,000 are counted**, the newest, shown as "1000+"

## Catch-up and backfill
- **Catching up** runs the 20 oldest gaps, oldest first, one at a time, in the background, each as it would have run at its own time: a routine with that date, a hook with that event. Catching up again takes the next 20
- **A failure doesn't stop it**: that one stays a gap and the rest go on. Nothing is retried by itself. A restart or an update resumes it
- **Shown as it goes**, and stoppable: the run in progress ends and the rest stay gaps. One notification at the end says how many worked. Its runs never count as the automation's last run
- **Listed first**: a dry run, or the dialog in the app, lists what it would take
- **Backfilling** gives a routine occurrences it never had, by its schedule over past days or at times I name, and then catches up. It's the only way to run as of a past time. They stay gaps until each succeeds or is dismissed, however old. One that would add more than 1,000 is refused
- **Only for routines and hooks whose runs stand alone**, and backfilling only for routines, since a hook's events aren't made up

## Servers
- **Runs without me**: no login, desktop session or display needed
- **Signing in without a browser there**: it prints an address I open anywhere, and takes back the address or code the sign-in ended on
- **The health check says when its secrets file is open to others**
- **Shows no notifications**: the desktops connected to it do
- **Managed in its own terminal**, with the same commands

## Remotes
- **Adding one**: a name and an SSH destination, as my own `ssh` takes it. It's checked before it's saved: reachable, the same app (or, unless I turn that off, another app on the same engine), and a compatible version. A host key SSH doesn't know, or that changed, is never accepted for me
- **Each is a file of its own**: one I put there is followed, with no review, since what it names runs on the other machine. A new address reconnects it, and one I take out is removed. A mistake in one is that remote's alone, and I'm told
- **Any macOS or Linux core can be one**, desktop or server. A Windows core can't, though a Windows desktop can add them. A core never shows its own remotes' things
- **Shown with mine**: its automations and streams are in the same pages, in a section under its name, and in the menu and the status, named `<remote>:<name>`. While it can't be reached, they show as last seen
- **From here I can** see its automations and their runs, run, dry-run, stop, pause, resume and fire them, catch up, backfill and dismiss their gaps, export their logs, and acknowledge its notifications. The remote does each one, and a run goes on if my connection drops
- **What's on a remote opens that remote**, in its own section or among the remotes, never my own Setup, Updates or app page
- **Only on the remote**: adding, trusting, editing, deleting, sign-ins, settings, templates and plugins. The UI says so, and a remote's problem says its fix is done there
- **Its runs stay there**: history is asked for when I look, a page at a time
- **All of it goes through my daemon**: while it's down, nothing is shown of a remote or done on one
- **What a key may do**: adding a remote prints the `authorized_keys` line that limits a key to the connection, or to only reading. Even an unlimited connection can't add, trust, edit or read secrets

## The relay
`autono-relay` shows every core on my phone, and only reads.
- **An app of its own**: its own binary and install, on Linux. How it runs is mine to choose, and its releases carry examples (a container, a systemd unit)
- **Each core apart**, never pooled: its status, in its own words, its automations and their latest runs with each run's outcome, reason and result, never its tool calls, logs or files. One it can't reach is **offline**, not red, with when it was last seen
- **Live** within seconds while a page is open, and a web app I can add to my home screen
- **A graph per core**: the [[#UI|desktop's]], with the same views, made for a phone. It fills the screen and moves like a map, and tapping a thing shows what it is and lights what it's joined to. A core too old to give its control loops shows only its graph
- **Notifications on my phone**: each core's own system notifications, once each, never what an automation sent; and its own when a core has been unreachable for 2 minutes, and when it's back. After an outage, the newest 10 and a count of the rest
- **Where they go**: browsers and ntfy topics, added and removed on its page, with a test
- **One relay pushes**: with several watching the same cores, `push: false` keeps the others quiet
- **A heartbeat** I can set is fetched only after a test I sent reached every target
- **Signing in**: one admin with a password, on each device
- **Updates itself** unless I turn that off. When it can't, it says why, and how to do it by hand
- **Reached only from its own machine** until I give it another address, and it warns that HTTPS in front is mine to add

### The relay, kept harmless
- **Taken over, it can only read what it already shows**: it shares no process, files or user with a core, and reaches each one only over SSH
- **The cores enforce it**: each limits the relay's key to reading, and the relay refuses a core whose key could do more
- **It holds no core's secrets**, only its own key, password hashes and push targets

## Notifications
- **From an automation**: a prompt with the `notify_me` tool, or a program, can send me a title and a message, at most 20 a run. An urgent one gets through Do Not Disturb, where the OS allows it, and stays until I dismiss it
- **Clicking one** opens its link, or else the run that sent it, and nothing besides
- **To acknowledge**: one that asks for it waits until I acknowledge it, with its button, by opening it, or from the CLI. Dismissing it doesn't. The automation is yellow meanwhile, even while it's paused. At 20 waiting it's red, and can't ask for more until I acknowledge some
- **The app's own**, on by default: when something turns red, once, on what's broken and not on each thing that needs it or each run it stops (a run stopped partway by a sign-in is told too, as the sign-in itself is only seen to fail at its next check); when what I was told of is well again, with nothing red left on it; when a catch-up ends; when an update installs. Nothing repeats while it stays red. What turned red while the daemon was stopped is told when it starts. What only setup can fix isn't told until it stops a run
- **Kept** for 30 days, or as long as I set, and until acknowledged. One keeps its ID when the app updates, so none I've already been shown is shown again
- **From remotes**: shown on every desktop connected, saying which remote. Acknowledging one anywhere acknowledges it everywhere. What was sent while a remote was out of reach is listed, not popped up; what it says as it restarts on a new version still pops up

## Status
- **Red**: something is broken or can't work without me: a run failed, was missed, skipped or needs a sign-in; something it needs is missing, untrusted or failing; a provider I've enabled can't be used; a file of mine can't be read, the config included, which every automation needs; setup isn't finished; a remote can't be reached, runs an incompatible version or has no daemon running; a part of the app is stuck; the daemon isn't responding
- **Yellow**: nothing is broken, but something wants me: a notification to acknowledge, gaps, a usage limit reached, no provider, a setting left in the wrong place, an update that failed, or something the app couldn't check
- **Grey**: nothing is on, and nothing else needs me. A paused automation is grey, with its problems still listed on it. The app is grey too for a moment after it starts, until it has heard how everything is
- **Green**: everything that's on is fine. Red wins over yellow, and yellow over grey and green
- **An automation is red as soon as something it needs is**, before any run fails, and doesn't run while that's so, whoever starts it. A run that comes due goes by the last check of each thing it needs, which can be a minute old. While something it needs is just being put right, such as an app being opened, it waits, a minute at most. One I start by hand has them all looked at once more first if something stops it; if something still does, it says what, and is over. What came due by itself is missed: once nothing it needs is red it runs, no faster than its rate, unless it's past its staleness; then it's recorded as missed. Of several times it missed, only the latest runs; the others are gaps where each of its runs counts. Every event it missed runs. The same goes for one that lacks what it takes to run (its folder, a provider it can use), or that needs something not read yet, and for a routine whose own file is broken, unless the fix takes its trust away: then it's recorded as not run. Its own last failure doesn't stop it, and nor does yellow
- **Pulsing**: something is running, mine or a remote's, whatever the colour. A run changes its automation's colour only once it ends: one that succeeds makes it green, or yellow where each run stands on its own and one is still a gap
- **Remotes count**: a remote's red or yellow is mine too
- **Within seconds**: a change shows almost at once, and a remote out of reach within a minute
- **Of anything**: `status` gives the app's status, or one thing's, as a tree of what's below it, with each thing's problems and their fixes when I ask. `status --check` checks everything again first, and fails while anything is red

## UI
The app can be managed without a terminal, and everything the UI does is in the CLI too.
- **Menu**: the version, the status in words with each reason, updates, and up to 10 automations, mine and remotes', the running ones first, then those that need me. Each entry opens what it's about. Automations opens its page: by a click on the entry itself on macOS, and by its submenu's first entry, All Automations…, everywhere
- **An app built on this one can add pages of its own**: the first group in the sidebar, each with a row in the menu, above Automations, if it asks for one. Opening the app shows Automations, or the one of its own pages it chose, while that's installed; Setup still comes first while something needs setting up
- **Such a page can be one to install**, with every automation it works with, in one go: the installer asks whether I want it, and Settings has a button to install or uninstall it. Installing it is one review and one yes: the review says what the page is for and what its automations can do, and the yes installs, trusts and turns on exactly what it showed. Uninstalled, the app is as if it never had the page: no page, no row in the menu, nothing that installing it added. What I installed myself stays, and so does what another page or anything else needs. What I made from the page's own templates goes with it, and the question names each. What its automations saved and their run history stay too, so installing it again goes on from there. Both happen completely or not at all, and say why when they can't. When something the page works with is missing, or new in an update, Settings says so and adds it, with the same review
- **One copy runs**: starting the app again never leaves two icons
- **Quit** stops the daemon too; opening the app starts it again
- **One window**, with a sidebar (Automations, Notifications, Setup, Settings, Updates), and Back and Forward through everything shown since it opened. Nothing opens a second one, and one that can't open says why in a notification
- **A page shows only what's true**: never a stand-in before the right thing. A click is marked at once, and the page before stays, taking no clicks, until the new one has what it shows; if that takes more than a moment the page says it's being read. A part slower than its page doesn't hold it back and says so itself, and a read that fails counts as an answer: the page shows with its error. The same holds for a choice inside a page
- **Automations**: routines and hooks in one list, each with its health, what sets it off in words, whether it's on, and its last run; then the streams, with who hears each
- **An automation's screen**: its status and what keeps it from running, its schedule in words with a picker to change it (on macOS; elsewhere as cron) or what it acts on, what it can reach or run, its runs in full, its settings and memories, and everything I can do with it. A stream has a screen too
- **Turning one on** is one review and one confirm, which trusts it and what it depends on, and resumes it. The review offers the permissions and sign-ins it still lacks, and says plainly what would keep it from running. One that's only paused needs no review
- **Missed occurrences** are caught up or dismissed from one button, each way showing first what it will take
- **Notifications**: all of them, those waiting for me first, filtered by what needs acknowledging, the system's, or the automations'
- **Graph**: the app in the middle, what each thing needs on a ring further out, and each remote a centre of its own with its automations around it, and nothing else of it. Pointing at a thing lights its lines and says how it is; clicking opens it. A legend of four groups hides and shows each: Automation for everything I installed and whatever only my things rely on, Remote, Internal for what the app has without them, and Shared for what so many things rely on that its lines would swamp the drawing, the model backend first. Internal and Shared start hidden, and hiding Remote hides each remote's automations with it. Hiding changes no colour, and what a hidden thing needs stays joined to what needs it. It zooms, moves, fits, and follows the status
- **Main loop**: the graph page's second view, a picture of how the app works: what happens reaches the hooks through the streams and the sequencer, and what they return goes to the writer or the dispatcher, and round again. It's drawn as two rings, and a button turns them into an hourglass and back. Behind the hourglass is a large faint dot, the app's status as the menu bar shows it
- **Automations**: its third view, live. Streams on the left feed the automations, and every job goes to the dispatcher on the right, which shows what's running, what's queued and in which order, what it holds until the same automation's job ends, and what ended last. A new job is seen going from its stream to the dispatcher. Clicking an automation opens its hooks: each with its triggers, the streams they hear, and what its action returns. One that can't be read, or whose stream isn't installed, is there in red
- **Dev mode**, off by default, adds two more views to the graph page, for whoever wants to see how the app works inside: evaluators and control loops. The bar with back and forward switches between them all
- **Control loops**: each thing stands above a line marked outside: its sensors come up from the line, its actuators go back down to it, and its controllers sit above it. A thing that judges itself ends at a figure of me, told by the status; a loop that nothing closes is drawn heavy and left open. Things tended alike share a frame, and an arrow from one thing to another says its change triggers the other. Only control loop elements are drawn, never an automation's own run. The legend hides and shows its groups here too, each view keeping its own choice, and this one opens showing only Internal and Shared
- **Evaluators**: a graph for each thing that's followed (the status, setup, automations, streams, notifications, remotes, updates and providers), from the state it's made of, through its evaluators, to what's shown. It opens on **Everything**, which shows them all together. Each change plays through as it happens: what ran, what came out the same and so went no further, and which of the graphs it changed. The latest can be played again, and each graph's last one is kept. A notification leads back to the change that sent it. When nothing happens, nothing moves
- **Setup**: each thing left that only I can do, one row each, with a button that does it. A provider is chosen from all that can be set up on this computer, each saying what it needs and which of the prompts waiting for one can run on it
- **Settings**: start at login, the providers, each with its problems, usage and settings, to add, disable or remove, remotes, folded to a line that says how many and what's wrong, and opened to see each with its problems and their fixes, and every app-wide setting
- **Updates**: the installed version and a newer one with their notes, automatic updates on or off, what an update is doing, and why one failed or waits
- **Copying**: any status, reason, error or output can be copied

## CLI
- **Every feature is a command**, with `--help`; a wrong subcommand is an error
- **One way to change any setting**, checked before it's saved
- **The guide** (`guide`) explains how to write an automation, a stream, a plugin or an app, every field of their files included, with examples that work
- **`automations check`** says whether one would run, without calling the model
- **`paths`** shows the folders I'd look for
