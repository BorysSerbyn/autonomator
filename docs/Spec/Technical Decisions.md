Back to [[Home]]. Driven by the [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]] and [[Spec/Requirements/Technical/Distribution|Technical: Distribution]].

## Decision: Go
The core is Go: a scheduled CLI doing mostly HTTP and JSON, shipped as a single static binary with simple tooling. It has the official Anthropic SDK (`anthropic-sdk-go`) and the official MCP SDK (`modelcontextprotocol/go-sdk`, co-maintained with Google).

### Rejected
- **Rust**: no official Anthropic SDK and a younger MCP SDK (`rmcp`); its performance and memory advantages don't matter here

## Decision: PolyForm Shield, not an open-source license
Autonomator is free for anyone to use, change and share, companies included and for their own work, but not to sell or to build a competing product from. The PolyForm Shield License 1.0.0 says exactly that in plain words, and an app built on it (a company's own, like the private ones that import it) is a permitted use: it doesn't compete. The license is source-available, not open source.

### Rejected
- **An open-source license (MIT, Apache, GPL)**: anyone could sell it or offer it as a paid service
- **PolyForm Noncommercial**: a company couldn't use it even for its own work without a separate license
- **No license**: nobody could legally use or change it at all

## Decision: Genkit (Go) as the AI framework
[Genkit](https://github.com/firebase/genkit) handles model calls, tool calling and prompts: a first-party Anthropic plugin built on `anthropic-sdk-go`, [Dotprompt](https://google.github.io/dotprompt/) built in (one file per prompt, YAML frontmatter plus a template), tracing that shows the exact prompt and tokens of a run, and one API across models. The accepted cost: a framework at the core, so leaving it would be a rewrite, and Claude-specific API features arrive only once its plugin supports them.

### Rejected
- **LangGraph**: Python/JS only; its graph orchestration solves branching, stateful agents, while routines are linear (gather, decide, act)
- **An existing agent runtime** (e.g. Hermes Agent): scheduling and MCP built in, but a Python runtime with its own always-on gateway, less control over the write path (guardrails in prompts rather than code), and a young dependency at the core. Revisit if routines ever outgrow fixed prompts

## Decision: model backends: an API key, or a headless agent CLI on my plan
The model loop sits behind a `Backend` interface chosen by `llm.backend`. `api` runs it in Genkit against a model API, Anthropic's paid per token. `claude-code` runs headless Claude Code on my Claude plan: a plan's credentials are reserved for Anthropic's own apps, and scripting Claude Code is the sanctioned way to use a plan from another program. Agent CLIs are a family: each (Claude Code, Codex; Gemini CLI or another later) is one `CLITool` plus a backend name, and gets prompt rendering, the loopback tool server, dry runs and the working folder for free. Claude Code is isolated from my own setup (no settings, hooks, plugins, slash commands, sessions or memory, and no inherited API key) so a run does only what its routine says and can't silently bill an API key. The accepted cost on `claude-code`: only `model` applies from the frontmatter, the loop is Claude Code's (I control max turns), and only Claude models run.

### Rejected
- **Passing plan credentials to Genkit or the API**: against Anthropic's terms, and blocked
- **API only**: everyone with a Claude plan would pay twice

## Decision: an in-process scheduler in a long-running daemon
`autono daemon` runs the daemon; the OS (a LaunchAgent with `KeepAlive`, or a systemd user unit) only starts it at login and keeps it alive. It polls every 30s rather than sleeping until the next occurrence, which keeps it correct across sleep and wake, and the same daemon runs on both OSes. Started by the OS with a minimal PATH, it adds my login shell's PATH (as Goose's desktop app does), so `claude` and MCP servers are found as in a terminal. That shell runs in a session of its own: an interactive shell started from a terminal takes the terminal's foreground, and the next command typed there read end-of-file from it. It runs at normal priority, not as a background process: macOS gives a `Background` job almost no CPU while the Mac is busy, so its heartbeat lapsed and frontends said it wasn't responding (and its runs, `claude` included, were throttled too), though it sits idle almost all the time. Stopping it signals the daemon alone (launchd does; systemd is told to, `KillMode=mixed`): it cancels its runs and records them as interrupted, where a run's own process signalled beside it could end first and be recorded as a failure.

### Rejected
- **OS scheduling** (launchd `StartCalendarInterval`, systemd timers): a job per routine rewritten on every settings change, per OS, and unable to report "missed" or "can't be scheduled"; cron schedules, staleness and catch-up are the app's policy

## Decision: every failure fails the run
"Success" means the routine did its job, not that the run didn't crash, so the outcome takes the strongest of: a backend error, a sign-in failing, a write whose last attempt failed, the routine's own `report_outcome` (where no report is a failure). Errors bubble up, with one exception: a tool error inside the model loop goes back to the model, which can often recover (retry, search differently); an unrecovered one still fails the run. Anything the daemon can't do is recorded as a run or a problem, never only logged.

### Rejected
- **Trusting the model's final text**: a model can say it posted when the post was refused
- **Treating an unreadable source as empty**: "no data" and "couldn't read" would look the same

## Decision: a routine declares its outcome contract, and the engine holds its report to it
A run reported "nothing to do" when its channel read returned only April's messages and it took that as "no thread today": the model's judgement passed a failure as a success. So each routine says, in `autonomator.outcome`, what done means and the only cases of nothing to do, and the engine turns that into a few lines at the end of its instructions, a `report_outcome` that offers only what the contract allows, a refusal (a tool error the model can correct) for a report that breaks it, and a verdict that fails a run whose report cites no declared case, or claims done while a declared write never succeeded. Cases are few by design, usually none or one: each is another way for a failure to pass as a success, and models writing routines tend to list too many. The prompt doesn't restate the contract, which the engine adds; it only drops rules that contradict it. Both keys are required for new and changed routines and templates, but a routine written before still runs, warned about, so an update never stops a schedule. `evidence` is optional: it's what to read in the record, and enforcing it would add weight to every report without making it truer.

Every run also keeps its tool calls with what they returned, clipped and redacted, so a wrong verdict can be traced to what the tools said.

### Rejected
- **A generic instruction and an open `nothing_to_do`**: what happened; the model decides on its own what counts as nothing
- **Requiring evidence for every report**: words the model writes either way; the declared writes and cases are what's checked
- **Recording an agent CLI's built-in tools**: `claude -p --output-format json` doesn't carry them, and codex's events differ by version; the app's tools are recorded the same way on every backend
- **Keeping whole tool results**: a channel read can return megabytes; 4 KiB a call and 64 KiB a run show what the model saw without growing history
- **Refusing to load a routine without a contract**: existing installs would stop running on update

### Deferred
- **An independent verifier model** that reads the run's record and judges the report: in our back pocket if the contract isn't enough. It doubles the model calls and is another model's judgement to trust

## Decision: a blank-slate engine; integrations are MCP servers
The engine knows no specific service, and the app ships with no integrations: a plugin is an MCP server registered in config, written in any language, so routines reach every service the same way and any server built for other MCP clients works as is. No plugin is defined in code (see "a plugin is a section of the config file; none is defined in code").

### Rejected
- **Bundled presets for particular services**: each needs upkeep and ties the app to services I may not use; `plugins add` covers them with no code
- **Go's `plugin` package**: Linux and macOS only, needs exact toolchain and dependency matches with the host binary
- **HashiCorp go-plugin**: a custom RPC ABI heavier than MCP, and plugins would only work with this app

## Decision: other apps import the engine as a Go module, through a small public surface
An app with its own templates and names is a separate repository whose `go.mod` requires `core/` at a pinned commit and whose main package calls `autonomator.Main` with an `autonomator.App`. Only `core/autonomator` and `core/serve` are public, so the engine stays free to change everything else. It compiles into one binary with nothing downloaded at run time, and the app's repository can stay private on its own. The build is shared too: the app runs this repository's Makefile and scripts from a checkout at the pinned version, with its own values, and the one autonomator-ui reads the app's name and CLI from its bundle.

The identity is said three times (the `App`, `install.sh` and the Makefile) because each is read where the others can't be: the binary at run time, the installer before anything is installed, the build before the binary exists. A test keeps them in step. What changes from build to build (the version, the checkout, the packaging layout, a bundle prefix of its own for CI) is set at link time in `core/autonomator`, so the link-time names stay inside this repository.

### Rejected
- **A fork per app**: every engine fix merged twice, and the copies drift
- **Templates fetched at run time**: a second distribution channel to secure, and the app would no longer be one verified artifact
- **Link-time values set by the app in internal packages** (`-X …/internal/…`): a renamed variable is silently ignored by the linker, across two repositories
- **Templates compiled into the binary**: `paths`, `uninstall` and frontends use the templates folder, and a shipped folder keeps templates readable and editable in a checkout

## Decision: serve's one client is a public package of the standard library only, `core/serve`
The core's remotes and the relay both talk to `serve`, and each had its own copy of the protocol: the messages, the line framing, dialing over `ssh`, the handshake, the session's reconnects, so every change to the protocol was two changes, in two modules. `core/serve` is the one client: the messages, `Conn`, `Command` and `SSH`, `Dial`, `Client` and `Link`. It imports nothing but the standard library, so the relay, a module of its own, takes it without the engine's dependencies; what a message carries that the core defines (its status and notifications) are type parameters each caller fills with its own types (the core with `runstatus.Status` and `notifications.Notification`, the relay with its generated ones). What a caller accepts of a `hello` (the core: its own app unless `remotes.other-apps`, never Windows; the relay: a key forced read-only, never Windows) is an `Accept` it passes to `Dial`; the protocol version is checked in the package. The server stays the core's (`internal/remote`), as do the names of a remote's things (`Join`, `Split`). A process group for `ssh` is the package's own per-OS files (a group on Unix, one killed whole when it won't close; on Windows only the `ssh` process, which starts none of its own).

### Rejected
- **A copy in each module** (what it was): the copies drifted (the relay's handshake and the core's said different things)
- **The engine's packages in it** (`procgroup`, `product`, `runstatus`): another module would take the engine's whole dependency tree, and the core's types with it
- **`any` for the status in a message**: each caller would decode it again

## Decision: pluginapi holds only what a plugin is written against
Since replaced by "a plugin is a section of the config file; none is defined in code": `pluginapi` is gone, and what was left of it is internal.

`pluginapi` has what an app's author writes: a `Plugin` that is either a preset external server (`External`) or Go code (`InProcess`, the fields that only Go code has), the `Host` the engine gives Go code, the run it serves, the server spec, two helpers for calling another server's tools, and `plugintest` for tests. Validating specs and plugins, expanding secret references and naming secrets in the store are the engine's (`internal/config`, `internal/engine`), so they change without breaking an app, and an app's plugins are checked once, when `autonomator.Main` starts. The engine's own record of a run (with every plugin's routine section) is internal too: a plugin only ever sees its own section.

### Rejected
- **One struct with every field, checked by hand**: which fields apply to which kind was only in `Validate`, and every caller asked `Serve != nil` again
- **Validation and secret expansion as methods on the public types**: every change to them would have been a breaking change for every app
- **A test host in each app**: each app wrote the same fake `Host`, and could drift from how the engine decodes sections

## Decision: in-process plugins' secrets are their own; external servers' are shared keys
Since replaced, for in-process plugins, by "a plugin is a section of the config file; none is defined in code": every plugin's secrets are the keys its server references.

An in-process plugin declares its secrets by name, with a prompt, and they're stored under `plugin/<name>/<secret>`: only that plugin reads them (`Host.Secret` refuses others), and `auth logout <name>` forgets them all. An external server references keys in its spec (`{key}` in `env` or `headers`), which are global: two servers for the same service share a key, and `auth logout` keeps a key another server still references. Both are signed in to with `auth login <name>`, from one list of what each name needs (the model backends' keys too), which `auth logout` and `auth status`, setup and readiness read as well.

### Rejected
- **Namespacing external servers' keys too**: a key referenced by two servers would be asked for twice, and specs written for other MCP clients name keys freely
- **Global keys for in-process plugins**: a plugin could read any secret by guessing its key; declared, namespaced ones keep it to its own

## Decision: a second account is the plugin again, under its own name
I'm in two Slack workspaces, and the same will happen with Google or Linear. An account (`plugins add slack-lca --account-of slack`) is the plugin under a new name: everything that already works per plugin name (OAuth tokens, an in-process plugin's secrets, its data folder, sign-ins, setup, readiness, trust, permissions) works for it unchanged, and it carries the plugin's description, `Prepare` steps and permissions, so the app never needs to know a plugin by name. What isn't per name, the global keys an external server references and a pre-registered OAuth app's client credentials, is moved under `account/<name>/<key>` when the account is resolved, so an account never reads or overwrites its plugin's: Slack without dynamic registration needs a Slack app per workspace, each with its own client ID and secret. It's resolved from the plugin's spec at every load, not copied into `mcpServers`, so it follows the plugin when an app update or my own override changes it. An account of an account is refused rather than resolved to its plugin: the name I gave would then mean something other than what I typed.

### Rejected
- **A plugin taking several tokens itself**: every plugin would need code for it, external servers can't, and their tools would need an account argument the model has to get right on every call
- **Two routines, one per workspace**: what I want is one answer across both (where Marco was mentioned, whatever his user ID in each), and the second copy of the routine drifts
- **Copying the server into `mcpServers` under the new name**: works for added servers only, shares the original's global keys, and doesn't follow later changes to the preset
- **Keys renamed by prefix (`slack-client-id` → `slack-lca-client-id`)**: guesses at a naming convention that keys don't have, and can collide with another server's

## Decision: a tool two servers offer is named `server/tool`; the model sees `server__tool`
Two accounts of one plugin offer the same tool names. The gateway already merges every server's tools into one list for every backend (Genkit's registry, and the one loopback server agent CLIs see), so the fix is there, once: a routine names a tool by itself while one server offers it, and as `server/tool` when it must say which. Tool names can't hold a slash, so the model calls it `server__tool`, its description saying the server. An unqualified name two servers offer is an error, never a pick: which workspace a post goes to mustn't be a guess. The routine's own name is what's recorded (calls, dry-run writes) and trusted, with the server beside it.

### Rejected
- **Prefixing every tool with its server**: would rename every existing routine's tools, and the prompts that mention them
- **Prefixing only the colliding ones, automatically**: a routine's tool names would change when a server it uses adds a tool
- **One loopback server per routine server for agent CLIs**: Claude Code would name them apart itself, but Genkit and Codex wouldn't, and the gateway would be per backend

## Decision: MCP connections use the official Go SDK directly
MCP sessions are opened with `modelcontextprotocol/go-sdk`; Genkit gets thin tool wrappers over them, limited to each routine's allowlist. This gives full control over the unattended path (a run never opens a browser; an expired or revoked credential is a distinct `needs-reauth`), and the allowlist and dry-run interception happen in my code.

### Rejected
- **Genkit's MCP plugin**: allowlisting and credential handling would happen inside a plugin I don't control

## Decision: a server that never answers fails what needed it, and a run's end reaches its plugins
A local server can wait forever without failing: a bridge to an app that isn't open waits for the app. Connecting to a server has a deadline of its own, 90 seconds, long enough for a first `npx`/`uvx` run that downloads the server; it's a timer stopped once connected rather than a context that ends, since a transport may keep the connect's context for the session's life (SSE's stream). A run's timeout bounds everything else: each gateway call is cancelled when the run ends, so an in-process plugin waiting on a server is cancelled with it, and closing the sessions is given up on after a grace period. Without that, a killed agent CLI left its calls running on the loopback server's connection, and closing the in-process plugin's session waited for them: the run never ended and the queue behind it never moved.

### Rejected
- **A deadline on every tool call**: some calls are long by nature (a script's first `git fetch` of the day); the routine's timeout is the limit I set, and it now reaches the calls
- **Cancelling a connect with a context deadline**: would end an SSE server's stream once connected

## Decision: concurrency via a per-credential refresh lock, not a run lock
Routines may run in parallel. The hazard that forced one run at a time is OAuth refresh-token rotation, so that's what gets locked: one refresh per credential at a time, across processes, re-reading the stored token after taking the lock. Routines that wait their turn still take a queue lock.

### Rejected
- **Parallel only for routines without OAuth servers**: would rule out most routines, and adding a server could silently change whether a routine may run in parallel

## Decision: a sign-in the server turned down is marked, not forgotten
When a server refuses a refresh or asks for a new sign-in, the stored credentials are kept and marked rejected, so setup and `auth status` show it signed out, and only if they're still the ones the run used. A sign-in, a refresh that works or a connection the server accepts clears the mark.

### Rejected
- **Deleting the stored credentials**: a refusal that was the server's mistake, or a race with another process's refresh, would lose a working sign-in and the client registration with it
- **Leaving it signed in until I look at the failed run**: setup would say nothing is left to do while every run needs a sign-in

## Decision: routines are Dotprompt files on the device
Each routine is one Dotprompt file in the routines folder; the binary contains none. Routine settings are Dotprompt extension fields (`autonomator.*`), the format's own mechanism for custom frontmatter, so they can't collide with Dotprompt keys, and the folder follows Dotprompt's conventions (`_name.prompt` is a partial). Routines change without app updates, and where to act and how to format belongs in the prompt, not code.

### Rejected
- **Routines in Go code**: every change would be a release
- **A manifest listing routines**: a second file to keep in step; the folder is the list

## Decision: a routine has one schedule, in its file
A routine's schedule is one of its settings: in its file, overridable in settings. Running the same thing on two schedules, or with different parameters, means two routines (e.g. one template installed twice). That keeps one routine as one thing in the menu, with one health and one history.

### Rejected
- **Schedules as separate entries pointing at routines** (as Goose does with recipes): one routine would have several healths and histories

## Decision: templates are shared routine files; one ships
A **template** is a routine file tracked in the repository's `templates/` so anyone can install it as is or adapt it, project-specific ones included; installed, it's an ordinary routine. "Routine" is what runs and "template" what's shared, so one thing never has two names. The app ships none of its own: templates are the user's or their team's to add, and the feature works with an empty folder.

### Rejected
- **"Recipe"** (Goose's name): a second name for a routine
- **Compiling templates into the binary**: sharing one would need a release

## Decision: `notify_me` is the app's own tool; no plugin is built in
A plugin is something I install: a section of the config file, or a folder. `notify` was the one plugin defined in code, brought in through the app's own plugin list, so plugins were two kinds of thing, the graph held a plugin node nothing could add or remove, and notifying, a feature of the app, went out through a plugin and back in (`Host.Notify`). Now `notify_me` is a tool the app gives a prompt's run itself, as it gives a program `$PA_NOTIFY`, and every plugin is one I add. A prompt asks for it by listing it under `tools`, with no server, so what a model may call is still all in what I trust (the review's tools), and a prompt that lists it depends on the `notifications` permission itself. A migration drops `notify` from each prompt's `autonomator.servers` (and `notify/notify_me` becomes `notify_me`) and from the servers its trust recorded, together, so a prompt trusted before stays trusted; it runs in the daemon, which converts the files and the trust at once.

The app's own tools are one list in the engine (`theAppsOwnTools`, filled where the engine's other lists are): each tool is one entry, with its name, what the model is told, its input, the permission it needs and what calling it does, and everything that needs to know about one asks the list, so a second tool is an entry and nothing else names it. The list isn't on the public `autonomator.App`: a list another app fills in code would be the in-code plugin again. Nor is it a field of the engine's `App`: what an entry needs (a run's changes, a permission node) would make the app depend on what depends on it.

### Rejected
- **Giving `notify_me` to every prompt**: it works with nothing written, but what a model can do would no longer all be in what I trust, and every prompt would need the notifications permission
- **Taking `notify` in `autonomator.servers` as an old spelling**: a special case read forever, where a migration converts once
- **Converting the files in a command and the trust in the daemon**: between the two, a prompt's file and its trust disagree, and it's untrusted
- **One tool named where it's needed** (the run's tools a list of one, and the prompt's permissions checking for `notify_me` by name): what one tool is would be spread over the places that use it, and a second would mean finding them all

## Decision: a plugin is a section of the config file; none is defined in code
With `notify_me` the app's own, nothing used the machinery for a plugin written in Go: `pluginapi.InProcess` and the `Host` it was handed, the app's own plugin list (`autonomator.App.Plugins`) and the presets it could hold, the config's `plugins` sections and a prompt's `autonomator.plugins` settings, their declared secrets, data folders and `Prepare` steps, and `plugintest`. A built-in plugin makes no sense to me: a plugin is something I install. So all of it is gone, and every plugin is an `mcpServers` entry (a folder added with `plugins add --dir` is one too) or an account of one. What was left of `pluginapi` described a server and a dependency, which only the core reads: how a server is reached is the MCP client's (`mcp.ServerSpec`, with the names of its auth and transports), and what a program's or a stream's file needs is `programs.Dependency`. The public packages are `core/autonomator` and `core/serve`. A plugin's dependencies are what its config entry can say, its permissions, and its sign-in: an app it bridges to, a permission or app only some of its tools need, and another plugin it uses could only be said in Go, so a plugin no longer names them, while programs and streams still name the apps they need. A `plugins:` section left in a config file is an error on the config, as any retired field is.

### Rejected
- **Keeping `pluginapi` public with what's left**: nothing outside the core imports it, and a public package is a promise kept to apps that would only ever describe servers in Go
- **Keeping in-process plugins for tests, as fake servers**: a hook in the product for its tests; a test that needs a server runs one, as the plugin trials run the test binary as a stdio server
- **`ServerSpec` in `internal/config`**: the MCP client would import the config file's package to learn how to reach a server
- **Reading and ignoring a `plugins:` section**: no plugin in use ever read one (`notify` took none), and the config's rule is that a retired field is an error

## Decision: every notification a run asks for is the app's
`notify_me` records each notification with the app, as one of the app's own about the run, and the frontends show it: on macOS autonomator-ui, on Linux the tray. A click then does what a click on any of the app's notifications does: it opens the notification's link if it has one, else the run it's about in its routine's or hook's window. Before, plain ones were posted by the plugin itself through the OS (UserNotifications as the app, the freedesktop service on Linux); a click then went to autonomator-ui, which knew nothing of it and opened Settings, so the default, what I expect, was missing: the run's details and output. The app's alerts (a routine, hook or stream that turned red; an update) are the same records, of another kind, with their only setting an on/off for the run ones (`runs.failure-notifications`); nothing a routine does changes them.

### Rejected
- **The plugin posting plain ones through the OS itself**: a click can't reach anything that knows the run (on macOS it goes to autonomator-ui, with nothing to open but Settings), and Linux showed them with no click at all
- **An app-wide click action with per-routine overrides**: it governed the app's notifications too, so a routine's setting changed what clicking "<routine> failed" did
- **The app notifying through `notify_me`**: the app's alerts would depend on a plugin, its trust and dry runs
- **Shelling out to `osascript` or `notify-send`**: notifications attributed to Script Editor rather than the app, or a tool that may not be installed
- **A click on the app's own opening a readable report of the run in another program**: leaves the app for a text file, when the routine's window shows the run with everything else about it. The menu's reason about a failed run opens the routine's (or hook's) screen on the run for the same reason, with a red dot before it to tell a failed run from the other reasons

## Decision: a notification to acknowledge, or with a link, is the app's own, handed over by the run
A routine that finds something I must act on (a request someone made of me) needs it to wait for me: an Acknowledge button on the notification, and the status asking for my attention until I acknowledge it. Waiting, the status and a list of what waits are the app's (run status, the frontends, the CLI), so `notify_me` with `acknowledge` doesn't show the notification itself: the run hands it to the app (through its submit, from `notify_me` or a `$PA_NOTIFY` line), which records it in the app's notifications file (kind `run`, about the run), kept while it waits, and puts the waiting ones in run status, which makes health `attention` (see the next decision) with one reason ("Needs acknowledgement"), whatever else is wrong. The frontends deliver it like the app's other notifications, with an Acknowledge action running `notifications ack <id>`; a click on it opens its run, as any about a run does, and acknowledges it (`notifications open` does both): opening it is seeing what it's about, which is all acknowledging means, so the click is the acknowledgement and the button is for acknowledging without opening. Dismissing it isn't: closing it, or its fading on its own, may be without reading it, so it still waits, and the frontends run nothing on a dismissal. A link a click opens (a pull request) is the same: only the app can act on a click, so a notification with a `url` goes the same way, and its click opens the link (`open-url`). Run status is rewritten as soon as one is recorded or acknowledged, under its lock and from the notifications file as it is then, so whichever writer is last records what's true, and `status --watch` shows it within its one-second poll; the daemon needs no wake, as nothing it runs changes.

### Rejected
- **The plugin posting it with an action button itself**: on macOS the button's answer goes to the app's main executable (autonomator-ui), not the run that posted it, which has ended; both would need the same category name, and registering categories from the core replaces autonomator-ui's
- **The plugin keeping its own file of what waits**: the engine would have to read a plugin's file to work out health, and know the plugin to do it
- **A setting or frontmatter key making all of a routine's notifications wait**: a routine sends both kinds (a summary, and each request in it); the model knows which needs acting on
- **Run status keeping only a count**: health and its reason are worked out from run status alone, and the reason names what waits
- **A click opening without acknowledging**: I'd open the pull request, then have to find the notification again to acknowledge what I'd just seen
- **Each frontend running `ack` after `open`**: two commands per click, in three frontends, that could drift; the core does it in the one command every click runs

Since replaced, for the record, by "compatibility with earlier records lives in migrations" (it has `source: run`, not a kind) and "the core gives its words and targets" (it stores its click's `action`).
- **Dismissing it acknowledging too**: a notification closed unread, or gone on its own, would stop waiting with nobody having seen it

## Decision: yellow (health `attention`) is what needs acknowledging; red wins over it
Something waiting for me to acknowledge it isn't something wrong: nothing failed, and nothing needs fixing, only my reading it. Red for it made a red dot mean two things, and `doctor` fail with nothing to fix. So the app's health has a fourth value, `attention` (frontends show it yellow): its causes are notifications waiting to be acknowledged and gaps to catch up (anything that wants me to look, not fix), each with its own reason. The order is error, attention, ok, none: red wins over yellow, yellow over green and grey. Health is worked out on every write from all that's true then (one function, `runstatus`'s `overall`, from the same rules as the reasons), never from what changed last: a failed run stays red whether a notification to acknowledge came after it or before, however many come, until no red cause is left, and only then is it yellow if something still waits. The reasons keep both: with red, "Needs acknowledgement" is among them, so nothing waiting is hidden. `doctor` lists what waits as warnings: it explains red, and fails only when something needs fixing. A routine's or hook's own health stays ok, error or none: acknowledging is the app's, not a routine's.

### Rejected
- **Keeping it red**: a request someone made of me would look like a failure, and a real failure would hide behind it
- **Yellow winning while something new waits** (the latest event setting the colour): a failure would turn yellow when a notification came after it, though it still needs fixing; the colour says the worst of what's true now
- **Frontends working out yellow** (from `pendingAcknowledgements` or `waiting`): a second copy of the rule, in Swift and in Go, that would drift; the core gives `health` and they show it as is
- **`doctor` failing on what waits**: its exit code says something needs fixing, and a script or check relying on it would fail for a notification I haven't read yet

## Decision: each run either supersedes the previous ones or stands alone, defaulting to supersede
What tells gcloud-login from timesheets is what a run covers: the same state each time, or a result of its own. Saying so is one setting on the routine or hook; health and catch-up follow from it. Superseding is the usual rule for health, so it's the default, and a routine or hook has gaps only once I mark it.

### Rejected
- **"Idempotent"**: it means running twice does what running once does, which is close but not the point; the point is whether a later run makes up for an earlier one
- **A boolean** (`catch-up: true`): it names a consequence, not what the runs are, and reads as a switch for a button

## Decision: gaps make it yellow, not red
Nothing is broken when the last run worked: there's a hole to fill when I have time. Yellow already means something to see to that isn't failing, and red stays for what's broken now. The failure behind a gap already turned it red and notified, so the gap itself notifies nothing.

### Rejected
- **Red until caught up**: red for a week over one missed day, hiding what's actually failing
- **Green with a count**: nothing would bring me back to the holes

## Decision: catch-up is bounded, and runs to the end in the background
Twenty gaps is about four working weeks of a daily routine: enough for a holiday, not an unbounded backlog of model runs. They run one at a time, oldest first, finishing everything without me: a routine's runs take turns anyway, so running several together would only change their order. A failure is one occurrence's problem, so the rest go on, and one notification at the end says what's left. What fails stays a gap, as it is: the next catch-up takes the oldest 20 again, and a gap I want to skip is one I dismiss, so what's skipped is always my choice.

### Rejected
- **Everything in the window at once**: a long absence would queue hours of runs and spend without a look
- **One run per press**: a button to press twenty times for what one press should do
- **Several at once**: they'd wait on each other for the routine's turn, in whatever order they got it
- **Stopping at the first failure**: one bad day would hold every other day back
- **Retrying a failed gap by itself**: a run that failed for a reason fails again until I've seen to it, spending runs meanwhile
- **Skipping gaps that keep failing**: the app would decide which results I can do without; dismissing says so

## Decision: a routine's occurrences are computed from when it was on
A routine's occurrences follow from its schedule, so they're worked out rather than written down: the daemon keeps when the routine was first turned on, its schedule last set or its runs came to stand alone, and the spans it was paused or off, a few times per routine. A changed schedule starts afresh, since the occurrences before were another schedule's, and so do runs that come to stand alone, for routines and hooks alike, since a routine doesn't owe catch-ups from before it promised them. Only the latest occurrence it didn't run is recorded as missed, as for every routine: that's the run it didn't do, the rest are gaps. The gap check walks its occurrences newest first and stops at 1000 gaps, so an every-minute schedule over a long window costs time, not memory, and history is read a file at a time, keeping only what each occurrence's gap needs.

### Rejected
- **Storing a missed record per occurrence**: a changed schedule would need a history of its own, and a frequent schedule over a long absence would write a record per occurrence
- **Counting the old schedule's occurrences after a change**: a log of every schedule it had, for a case where starting afresh is what I mean

Since "a routine's gaps are an archive of what it didn't run, opened by what happens", reversed: nothing is kept of when a routine was on. A gap opens as the clock passes an occurrence it didn't run, or a run of it doesn't succeed, so time it was off has none because nothing was passed while it was off. A changed schedule no longer starts afresh: the gaps it has stay, as backfilled ones always did.

## Decision: occurrences are computed in one package
An occurrence is when something is due, past or future, so when something happens or happened is one set of rules: a schedule's next occurrence, the latest due, the ones while a routine was on, the backfilled ones, and whether one is too late to start (past its staleness). They live in `occurrence`, which builds them on the fly from what a routine is (its schedule, when it was on, its backfilled times) and hands them out lazily, newest first into the past or oldest first into the future, for as long as the caller takes them. It's pure and knows nothing of runs or health: the daemon takes the latest due, the dispatcher asks whether an event went stale, the gap check takes the past and checks each against the successes and dismissals, catch-up and backfill take the occurrences they run, and `show` and the schedule tools the next ones. Each consumer bounds what it takes: the gap check (in the engine, beside run status, which shows "1000+") stops at 1000, and a backfill is held to that same cap, since what it makes are gaps.

### Rejected
- **Each consumer stepping through cron itself**: the scheduler's latest due, the gaps' walk, a backfill's days and `show`'s next times were four loops over the same schedule, each with its own idea of the bounds
- **A cap in the package**: a limit that suits gaps would cut the scheduler's or a backfill's walk short
- **Occurrences listed ahead** (a stored row per due time): a store to keep in step with every schedule change, for what the schedule already says

Since "a routine's gaps are an archive of what it didn't run, opened by what happens", the occurrences while a routine was on are no longer computed: `Listening` is a schedule's times since a moment, which the clock asks for what it passed over and a migration for what an earlier version left.

## Decision: a routine's open occurrences are state, kept by one rule that reading them follows too
Working out an every-minute routine's gaps means going through some 20,000 runs over 14 days. A gatherer worked them out again after each load of the installations and every 5 minutes, from a cache of every ended run in the window that each process kept (about 17 MB for 50,000 runs); now the daemon holds each routine's open occurrences (at most 1000) on its node, as state, changed by what happens, and reads them from history only as it starts, when what they follow from changes (its runs coming to stand alone, its window, its schedule, its stream: the occurrences before were another footing's) and for a backfill (a time backfilled comes due at once, but one that already succeeded is closed, which only history knows). Holding and reading go through one rule (`engine/internal/gaps`), in three steps: an occurrence comes due, a run ends, a dismissal closes. Live, the clock says what came due (every occurrence it passes, the one it runs included) and each run and dismissal says itself; read from history, the occurrences its schedule had since it started listening, its runs and its dismissals are told in the order they happened. So what's held and what's read can't disagree, as two rules for them soon did: a failed run by hand of a hook on events was a gap read from history and not one held, and an occurrence the clock handed on that was dropped before a run (paused meanwhile) the reverse. The one the clock runs waits, not shown while it has no record and could still run (within its staleness, or running), as the newest occurrence did before. Status, `gaps`, `catch-up` and `dismiss` read the daemon's, never history. A read from history can take seconds, and what happens meanwhile (an occurrence coming due, a run ending, a dismissal) is kept for it and told again over what it read, which goes in as a state change: the read was of the moment it started, and what came after isn't lost. Reading at the start costs what the first read did (about a second for 50,000 runs); after that it costs nothing.

### Rejected
- **Working them out again on every pass, or every 5 minutes**: over a second of reading for each every-minute routine, again and again, for what the runs ending already say
- **A cache of the window's ended runs**: memory that grows with how often a routine runs, not with what's installed, to answer a question whose answer is far smaller
- **A cache file of outcomes**: a second record of the runs to keep in step with them
- **Saving them in `state.json`**: a thousand gaps per routine written after every change, for what the runs on disk say anyway
- **A rule for what happens and another for reading history**: two explanations of one thing, which disagreed within a week
- **The clock telling only the occurrences it skips, every drop recording a run**: the rule would rest on every path that drops a due remembering to record one, and a daemon stopped between the two records nothing

Since "a routine's gaps are an archive of what it didn't run, opened by what happens", reversed: the gaps are an archive, a log, not state on the node, and they're never read again from history (but a backfill's times, which only history can close). The one rule stays, with what opens a gap narrowed to what wasn't run; the footing they were opened on, and starting afresh when it changes, went.

## Decision: a catch-up's end opens its gaps through show-run
Its notification is about a routine or a hook, like a failure's, so a click answers `show-run` for it, with `gaps` true saying to open its screen on its gaps. A frontend that doesn't know `gaps` still opens the right screen.

### Rejected
- **A new click action (`show-gaps`)**: a frontend that doesn't know it would open nothing

## Decision: any occurrence without a success is a gap, whatever the reason
A gap means a result is missing, and it's missing whether the run was missed, failed, needed a sign-in, was held back by the usage limit, was stopped, or never happened because the routine couldn't run (a folder missing, a permission lost). So every occurrence is treated the same way, and only a success or dismissing it closes one. Time while it's paused or off (`enabled` false), or not yet turned on, has no occurrences: not running it then is my choice, and a routine I've only just made mustn't start with a backlog. Once an occurrence has succeeded (or been dismissed), it's closed for good: a stream printing an old event again, after it forgot it, mustn't reopen it.

### Rejected
- **Some reasons not counting** (a stopped run, a sign-in, the usage limit, an occurrence a later one followed within its staleness): each needs its own branch and its own question, and none changes that the result is missing

## Decision: a catch-up has its own stop request
Its runs end when it does, so they watch nothing themselves; the routine's stop request stays for its other runs. With one file for both, a stop meant for the catch-up would also end a scheduled run waiting behind it, and one meant for that run would end the catch-up.

### Rejected
- **One request per name for both**: the wrong one stops

Since "one run record, on a hook that lasts, and every run through the dispatcher", there's no request to share: `stop` asks the daemon, which ends the catch-up and the routine's runs together, in memory.

## Decision: a stop request stops every run that began before it
Run status keeps one last run per routine, and a routine can have a run going and another waiting (from the daemon, a terminal, a frontend). A request taken by the first to see it stopped one of them: the other ran on, and `stop` either waited out its minute for it or reported the stopped one while the other still ran. So the request is a time: every run that began waiting before it ends (each run's own watch and the dispatcher compare that time), and nothing takes or removes it: a run whose watch polls after `stop` has seen the others end still finds it, and a run that begins later compares its own start with it. A run that began after it isn't stopped, so a new event isn't dropped by a stop still being carried out.

### Rejected
- **One request per run**: `stop` would have to know every run, in every process, before it asks
- **The first to see it takes it**: only one of two runs stops

Since "one run record, on a hook that lasts, and every run through the dispatcher", every run is in the daemon, so a stop is a request to it, which drops what waits and cancels what runs at once: no file, no poll, and nothing to compare by time.

## Decision: a routine's lock goes with its program
A program's process group outlives the CLI or daemon that ran it, so its routine's lock, held only by the runner, ended first: a daemon restarting marked the run interrupted while it still ran, and could start another beside it. So the routine's lock is taken as holds are (`filelock.Take`) and given to the program, and a run is marked interrupted only when its routine's lock is free: at start, running or queued; on each pass, running only, since what waits in the dispatcher holds no lock. A run takes its lock before it records `running` and records its end before it lets go, so a free lock means nothing records it any more.

### Rejected
- **Marking only at start**: an orphan's run would show `running` until the next restart

Since "the daemon runs every run, so what runs are kept apart in memory", reversed: there's no lock to give, and a daemon starting fails every run it finds going as interrupted.

## Decision: backfill makes occurrences and hands them to catch-up
Backfilling and catching up both run occurrences as of their times; the only difference is where the occurrences come from. So a backfill only adds times to the routine's backfilled ones, and catching up does the rest: the runs, progress, `stop` and the notification. They're kept as times until each succeeds or is dismissed, since nothing about the schedule says they exist, and a schedule change leaves them, as they were never its occurrences. A routine whose runs supersede has no gaps, so it has nothing to backfill into.

### Rejected
- **A run as of a past day beside it**: two ways to run as of a time, with two sets of rules
- **Backfilling hooks**: their occurrences are events, which would have to be made up

## Decision: dismissing is kept apart from runs
Dismissing a gap says its result isn't missing, as a success would, for good: a later run of it doesn't reopen it. It isn't a run, so it isn't a run record that listings would have to leave out; runs stay in time order, catch-up runs among them, and a failed run whose occurrence I dismissed only says so (`dismissed`). Each routine's and hook's dismissals are a small list of occurrences, held in its state as its gaps are, read beside its records when gaps are worked out from history, and pruned to its window as one is added.

### Rejected
- **A record with an outcome of its own**: a run that never ran, in every listing of runs unless filtered out

Since "a routine's gaps are an archive of what it didn't run, opened by what happens", a dismissal is its gap closed and marked dismissed, in the gap archive; the runs read it there.

## Decision: missed occurrences are resolved from one button, all at once
Catching up and dismissing are two answers to one question, what to do about the holes, so the screen has one button for it, Resolve Missed Occurrences…, beside Run and Pause, and one yellow line beside it says why it's yellow, so nowhere else repeats it. Catch Up and Dismiss each open a dialog complete in itself: what it does, every occurrence it will take in a table that scrolls, and Cancel and Confirm, so what I confirm is exactly what I see. They act on all the gaps (a catch-up on its oldest 20): picking single occurrences is the CLI's and Claude's, where I can name one. While a catch-up runs, Stop takes Run's place, where I'd look to stop a run, and its card shows only its progress.

### Rejected
- **Catch Up and Dismiss as separate buttons on the screen**: two buttons for one question
- **Explaining the yellow in the dialogs or the progress card too**: the same words in several places, for what the line beside the button already says
- **Selecting gaps in the table**: a checklist to manage for what's almost always all of them

## Decision: one Notifications screen, filtered by the core's two sources and what waits
Every notification ends up in one list, Notifications (which replaced Acknowledgements, a screen only for those waiting): the ones waiting to be acknowledged pinned at the top, the rest under them, each newest first. Its three pills are single-select and each is one of the core's filters, so filtering is as simple to look at as to program: **Needs acknowledgement** (`--waiting`), **System** (`--source system`) and **Automations** (`--source run`); choosing the chosen one again shows them all. The source is who made it: **system** is everything the engine makes itself, kinds `failure` (a routine, hook or stream that turned red) and `app` (updates, setup); **run** is what a routine or hook asked for in its run (kind `run`). The core sorts and classifies (`notifications list` gives `source` and `waiting`, in its order, with `--source` and `--limit`), so the menu bar app and the Linux and Windows window app show the same thing without a copy of the rules each. Pages of 50 with Show More, each asking the core for one more than it shows, to know there's more; how many are kept (200, 30 days) is two settings, as history's retention is, and what waits is never dropped.

### Rejected
- **A failed run's notification under Automations**: it's about an automation, but the engine made it; "system" means the engine's own, so the pill says who spoke, not what it's about
- **Two groups of filters (source, and state) or a Failed pill**: more to read and to combine for little gain; one row of three pills, one at a time, is the simplest to scan
- **Sorting and classifying in each frontend**: two copies of one rule (in Swift and in Go) that would drift; the core already knows kind and acknowledgement
- **Endless scrolling, or numbered pages**: Show More keeps the newest in view and needs no page state the core would have to hold
- **Acknowledge beside the text, as the other rows' chevron is**: the button took a column of its own and squeezed the title and text sideways, worst in the rows that matter most; a waiting row is taller instead, with more of its text and the button on its own line under it, where the text starts
- **A count in the menu's status line** ("2 notifications need acknowledgement"): it stretches the tray's menu, and the Notifications item beside it already says how many ("Notifications (2)"); the line says only "Needs acknowledgement"

Since replaced, for how a notification is classified, by "compatibility with earlier records lives in migrations": a notification stores its `source` (system or run), and its `kind` is gone.

## Decision: program, hook and stream templates ship as source, built when they're installed
A program, hook or stream shared as a template is a folder: its description file, its executable or the source it's built from, and `template.yaml`, which says how it's installed. An executable that's a script ships as it is. A compiled one ships as source with the command that builds it, run when it's installed, in a temporary copy of its folder (a source folder several templates share, for one Go program used by two streams and three hooks), with my own toolchain: what's added and trusted by checksum is what was built here, from source anyone can read in the repository. The cost is the toolchain (Go, or Swift with Xcode's command-line tools), which people who share programs like these have; one that's missing is named. Installing adds it exactly as the commands that add one from files do (`App.AddProgram`, `AddHook`, `AddStream`, which the commands call too), so it's off and untrusted like anything I add. A hook template brings its stream's template when I don't have the stream: a hook without its stream can't be added, and asking me to install two things in order for one is busywork. Parameters are filled into the description file when it's installed (a stream's `args`), not kept as settings: a program, hook or stream has no parameters of its own, and its description file is what's trusted.

### Rejected
- **Prebuilt binaries per OS and architecture**: a build matrix and binaries in git nobody can review, trusted by a checksum of something no one read; on macOS, unsigned downloads carry quarantine, and a binary built here doesn't
- **Building on first run**: the trusted checksum would be of something that doesn't exist yet, and a missing toolchain would surface as a failed run, not at install
- **Listing a hook's stream template as an entry of its own**: Claude offered the two as separate choices, and a stream alone does nothing; the hook's entry carries it (`withStream`), and the stream stays installable by its ID
- **A hook template naming its stream's template ID**: the hook's file already names its stream; the template of that name is found, and the templates' check makes sure there's exactly one
- **Parameters as settings (`hooks.<name>.params.<param>`)**: no program, hook or stream reads settings for its arguments, and a setting changing them would change what was trusted without a review

Since replaced, for how a template says what it brings, by "a template brings templates, in one list": `withStream` and `withApps` are one `with`. Since replaced, for how it's added, by "one runnable, one store, one folder and one verb set": a program or hook template is added as a routine (`App.AddRoutine`).

## Decision: `autono events` streams what the app tells me, and `$PA_APP` names the app
A hook should be able to act on what the app itself tells me: forward a failure to a chat, light a lamp while something waits. The app already streams its notifications and its status to its remotes (`serve`), so `autono events` follows its own `serve --read-only` and prints them as a stream's event lines: each notification once, by its ID, and each change of health. Its cursor is a position, the time of the newest notification it printed: a first start (no cursor) prints the time it started and skips what was there, so installing it fires nothing for the past; a restart skips what the core replays more than an hour before the cursor, since the stream's runner forgets IDs after 7 days while the core keeps notifications 30, and prints the rest for the runner to drop by ID, so one written after a newer one was printed (a clock step) still comes. A cursor that isn't a time is a first start too. Health changes are counted from `status` asked on connecting, so a restart doesn't announce the health it already had. Programs and streams also get `$PA_CONFIG`, so the template follows the app under the config it runs with. The template that runs it, `app-events`, is Autonomator's first, a few lines of shell; it needs the app's executable, which a program can't find on its own (the CLI may not be on its PATH, and an app built on the engine has its own name), so every program and stream gets `$PA_APP`, the running executable's path. It's not an MCP tool: it never ends. Windows is left out for now: a Windows core can't serve yet.

### Rejected
- **A built-in stream in the engine**: a second kind of stream to supervise, trust and show, for what an ordinary stream does with one command
- **Reading `notifications.json` and run status directly**: a stream depending on the core's files, which only the core and the CLI read
- **`$PATH` lookup of the CLI's name**: wrong for an app built on the engine, and absent where the CLI isn't linked

Since replaced, for how a hook hears the app, by "a hook hears the app's events on its built-in stream `app-events`": `autono events` and the template are gone. `$PA_APP` and `$PA_CONFIG` stay, for any program that calls the app.

## Decision: programs ask the app to notify through a file, `$PA_NOTIFY`
A program or program hook (one polling GitHub for review requests) needs the app's notifications: one posted with `osascript` is Script Editor's, and a click opens Script Editor, not the pull request. It names a file in the run's environment, as `$PA_RESULT` does, and writes a JSON object a line to it; the app reads it when the run ends and records each valid line as one of its notifications about the run, so it opens the link, waits to be acknowledged, and is in the run's history like the rest of the run. A file keeps a program's contract what it was: environment variables and files any language writes, nothing to link or connect to, and it runs by hand all the same. At most 20 a run: a loop gone wrong mustn't bury me. A bad line is noted, not fatal: the run did its work; a notification it got wrong is the program's bug to see in its record.

### Rejected
- **Marker lines on stdout**: stdout is the run's output (a stream's is its events), and a line a tool it calls happens to print would notify me
- **A socket or the CLI (`notifications add`)**: a server to keep up, or the app's CLI on a program's fixed PATH and its config to find; and notifications from runs that end up dry runs would have to be held back by whoever's listening
- **Reading the file as it's written**: notifications sooner within a long run, for a tail to keep up and a partly written line to handle; the programs this is for run seconds

## Decision: one cap per run for every notification it asks for
A run may ask for 20 notifications, whichever way it asks: a plugin's (`notify_me`) and a program's `$PA_NOTIFY` lines count together, against the app's notifications, as the daemon adds each (`File.Add`). A loop gone wrong mustn't bury me, and a cap one way of asking ignores is no cap: an LLM routine calling `notify_me` in a loop had none. Counting what's in the file needs no counter kept anywhere else, holds whichever process ran it, and a dry run, which records nothing, still says which would have been dropped.

### Rejected
- **A counter in each caller** (the program's loop, the plugin host): two counts of the same thing, and the host's would live in a process the plugin's server shares with nothing
- **A cap per routine over a time window**: a routine that runs often and rightly notifies each time would be cut off by its own history

## Decision: a notification's words are rendered when it's recorded
A system notification about what turned red takes its title and body from the reason's words (`said.Text`), rendered as it's recorded, so a saved notification holds text and nothing else. Whatever reads a notification (the frontends, a remote's copy, the relay, an older version) reads `title` and `body`; values with holes in a stored record would need the edge's words wherever it's read, and a remote's or the relay's reader has none of this core's.

### Rejected
- **Keeping `says` and `bodySays` beside the text, worded when listed**: a second copy of the same words that only this core's CLI could read, and a record that read differently depending on who read it

## Decision: cgo for macOS permission checks, and only there
The core is pure Go, except one darwin-only cgo file: sysenv's permission checks (`permcheck_darwin.go`), since IOKit's, Accessibility's, CoreGraphics', UserNotifications', EventKit's, Contacts' and AVFoundation's answers are Objective-C or C calls that must come from the process macOS attributes to the app. It builds only with `darwin && cgo` (without cgo, every permission is "unknown"), so Linux and Windows builds and cross-compiles stay CGO-free, and Linux uses D-Bus and file access in pure Go. The frameworks are linked directly: from the dyld shared cache they add no measurable start-up time to a command.

### Rejected
- **Checks in autonomator-ui** (the core asks the Swift app): the daemon would depend on the menu bar app running, and on Linux there's none to ask
- **A separate small Swift or Objective-C helper binary**: another executable to build, sign and ship for a handful of calls

## Decision: frontends talk to the core through the CLI only
Since replaced, for how `status --watch` follows, by "commands ask the daemon over a local socket": it's a `watch` request on the daemon's socket, which sends each change, so no file is checked, and the push over a local socket rejected below is the core's own, behind the CLI. Frontends still only run the CLI.

The CLI is the API: a frontend runs commands with `--json` to read state and make changes, and follows run status with `status --watch`, a long-running command that prints a JSON line at once and on each change. It reads none of the core's files, so the files' places and shapes stay the core's to change, and a frontend needs nothing but the CLI. The core never needs to know a frontend exists, either side restarts independently, and the same works on any OS. Frontends hold no logic: the core decides health, and the one thing a frontend judges is whether the core is responding (the daemon's heartbeat, `validUntil`).

`status --watch` checks the file's time and size every 250 ms: a stat, next to nothing, with no file-watching dependency, and the dot and the windows follow at once (a second was long enough to see Run Now wait before it became Stop).

### Rejected
- **Frontends reading the run-status and notifications files** (as they used to, with a folder watch): a second interface beside the CLI, tying the UI to the core's file layout
- **Push over a local socket or XPC**: a protocol and a connection lifecycle to maintain for no gain at this scale; reconsider if a frontend ever needs live streaming of a run
- **Polling `status --json` from the UI**: a process every few seconds, and a slower dot

## Decision: frontend types are generated from the Go types
The Go types are the source of truth: `make contracts` emits JSON Schemas and `contracts/openapi.yaml` (descriptions from fields' `desc` struct tags and the contract package's table of type descriptions), and autonomator-ui generates its Swift types from it at build time (Apple's swift-openapi-generator), as Goose generates its UI's client from its Rust types. The core and the UI ship together, so decoding the full types is safe.

### Rejected
- **Hand-written Swift types**: they'd drift from the core unnoticed

## Decision: no comments in code; contract descriptions are `desc` struct tags
Code carries no comments, doc comments included: names and structure say what code does, and reasons live here. Only compiler and tool directives stay (`//go:build`, `//go:embed`, `//nolint`, `# shellcheck`, the cgo preamble, shebangs, `swift-tools-version`), and text that is data (YAML, Dotprompt templates, docs, generated contracts, the installer's header that `install.sh --help` prints). The linters' rules that ask for doc comments (revive's `exported` and `package-comments`) are off. Schema descriptions in `contracts/` come from a field's `desc:"…"` tag and, for a type, from `typeDescriptions` in `core/internal/contract` (keyed by `reflect.Type`, so a renamed or moved type fails to compile there).

### Rejected
- **Go doc comments as schema descriptions** (read from source with `go/parser`): the contract depended on comments, so they couldn't go
- **A `desc` tag on a blank `_ struct{}` field for a type's description**: it changes every described type's layout and its reflection (the guide reads `store.PluginFileKeys`'s fields one by one), for text only the generator reads

## Decision: autonomator-ui is a separate Swift app, macOS only
The UI is a native SwiftUI/AppKit app, separate from the Go core, which stays pure Go (but for one cgo file, see "cgo for macOS permission checks, and only there"). Every cross-platform option loses on macOS what the Swift app does well (dependable notification clicks, time-sensitive notifications, native menu bar behaviour, about 11 MB idle), so Linux has a frontend of its own (the tray, below). The app is named for being a UI app (autonomator-ui); the indicator is its menu bar part.

### Rejected
- **A Go menu bar library** (e.g. `fyne.io/systray`): one binary, but reaches AppKit through cgo
- **Tauri v2**: a new language; on Linux, clicking the tray icon fires no events; no time-sensitive notifications; a web runtime's memory
- **Wails v3**: the core's language, but in beta, with an unstable tray API
- **Qt 6, Fyne, Flutter, Electron**: a heavy toolchain, non-native windows without notification clicks, uneven Linux plugins, or far too heavy
- **Native shells per OS with one shared web UI**: only pays off if a Linux menu bar app is wanted; the UI having no logic keeps a second shell cheap if it ever is

## Decision: Linux's tray is a small pure-Go process; its windows a separate one, on demand
The Linux frontend is autonomator-tray, a Go binary on `fyne.io/systray`, which speaks StatusNotifierItem and dbusmenu straight over D-Bus (godbus): no cgo, GTK or libappindicator, so it builds CGO-free like the core, ships as one small static binary beside it, and stays about 10 MB resident, all day. Notifications go to `org.freedesktop.Notifications` the same way, with a default action for clicks and buttons for asking. It's a frontend like autonomator-ui (the CLI only, no names of its own), in its own Go module so the core's dependencies don't grow. Its icon frames are PNGs made from the app's logo when it's packaged, so the running tray only loads files; busy is two frames shown in turn rather than an animation, a signal every 0.8 seconds and only while a routine runs, and a running routine's dot in the menu is its two dots in turn on the same signal (a menu item's icon can't animate). Windows are a separate process (autonomator-windows, below), started when one is opened and gone when it's closed, so the toolkit is never resident. On stock GNOME a StatusNotifierItem shows only with the AppIndicator extension, which Ubuntu enables by default; any toolkit's tray has the same need. The menu is changed in place rather than rebuilt on every status: a rebuilt menu is first sent without its submenus' rows (the library's workaround for GTK's dbusmenu), and recent Plasma then won't open a submenu that's still empty, so Routines › could stay closed until the menu was read again.

### Rejected
- **GTK in the tray process** (libayatana-appindicator through cgo): cgo in the Linux build, and a GTK stack resident all day for an icon and a menu
- **WebKit-based** (Tauri, Electron, Wails): a web engine resident for an icon and a menu, tens to hundreds of MB; Tauri's Linux tray fires no click events
- **One process for the tray and the windows** (Fyne's own tray): its OpenGL window stack, through cgo, would stay loaded while no window is open, which is nearly always
- **Notifications through `notify-send`**: may not be installed, and gives no clicks back

Updates are the window's Updates, as on macOS. Whatever the tray waits for (a CLI command, the notification service) has a time limit: one that hangs mustn't stop notifications or update checks for the rest of its life.

## Decision: Linux's window is Fyne, a process of its own while it's open, in a module of their own
autonomator-windows is Go on Fyne, so it uses the tray's CLI runner, app discovery and window function as they are, builds with the same toolchain, and runs on X11 and Wayland from one binary (GLFW 3.4). The tray starts it for the window, and it exits when the window closes: the toolkit and its OpenGL stack are loaded only while the window is open, and a window that can't open (no OpenGL, a broken display) costs the tray nothing. The window app is required on a Linux or Windows desktop: when a window can't open, the tray says why in an alert, and that `autono` still works in a terminal; no screen opens in a terminal. A terminal fallback meant a second way to show every screen (a CLI command per window kind, the core giving one with every target, finding a terminal on Linux and quoting for PowerShell on Windows), all tested and documented, for a case where a terminal is the better place to type `autono` anyway. The one window is a file lock the kernel releases however the holder exits, with a socket beside it to tell the open window that a later start replaces it; it needs no session bus and is tested without one. It's a module of its own inside the tray's because Fyne moves shared dependencies (it requires a newer `fyne.io/systray`) and needs cgo: in its own module the tray's dependency versions, binary and CGO-free `go build ./...` stay exactly as they were.

### Rejected
- **GTK 4 through gotk4**: cgo as well, a GTK stack, and much longer builds; Go bindings less settled than Fyne
- **A web UI** (Wails, a WebKitGTK window): a web engine per window, and a second language for the views
- **One resident windows process** the tray talks to: a toolkit loaded all day, or a lifecycle to manage, for windows opened now and then
- **One window through the session bus** (a bus name, a method to show a screen): needs a bus; the lock works anywhere and is simpler to test
- **The windows in the tray's module**: Fyne's requirements would move the tray's own dependencies, and its CGO-free builds of `./...` would fail on Fyne's cgo
- **Opening a screen that can't be a window as its command in a terminal** (as it did): the first terminal found on Linux (`$TERMINAL`, then a list, each with its own flags), a PowerShell console on Windows, a command per window kind in the tray and in every target from the core, and packages without the window app: much to keep for what an alert and a terminal the person opens do as well

## Decision: the Linux windows app is built in Docker
Fyne needs cgo against Linux's OpenGL, X11 and Wayland headers and libraries, which a Mac doesn't have, and releases are built on my Mac. `make package-linux` builds autonomator-windows in a Debian 12 container (the Go image of `go.mod`'s version) holding both architectures' libraries (Debian multiarch) and a C cross compiler for the architecture the machine isn't: both build at native speed from one image, with no emulation. Debian 12's glibc makes a binary that runs on glibc 2.34 or later (Ubuntu 22.04, Debian 12, Fedora 35 and newer). Any Docker works (OrbStack, Docker Desktop, Colima, Docker on Linux); Go's caches are kept in Docker volumes (see below for the binary's). On a Linux machine with no Docker, `LINUX_WINDOWS=native` builds it with the machine's own libraries (which `make deps` installs), for its own architecture; every package has the window app.

### Rejected
- **fyne-cross**: the same containers behind another tool, with its own images and versions to track, for what one Dockerfile does
- **zig as the C cross compiler**: it brings no OpenGL, X11 or Wayland headers and libraries; they'd still come from a Linux system or packages
- **Building in an OrbStack Linux machine**: tied to OrbStack, and a machine to keep provisioned
- **A container per architecture under emulation** (`--platform linux/amd64`): slower, and dependent on Rosetta or QEMU
- **Packaging without the window app** (`LINUX_WINDOWS=none`, as it did): the tray needs it to show any screen

## Decision: the Linux tray starts at login from an XDG autostart entry
The installer writes `~/.config/autostart/<Command>-tray.desktop`. Every desktop session runs autostart entries (GNOME, KDE, Xfce, Cinnamon, MATE, LXQt), only graphical ones do, so a server or a headless session never starts the tray, and the tray gets the session's environment (its display, its terminal). Turned off, the entry is hidden (`Hidden=true`), which every desktop honours. The installer starts and stops the tray itself: it finds the running one by its executable, waits for it to exit before starting the new one (as for macOS's login items), and starts it in the environment the old one ran in, so an update run from a shell without a display still restarts it on the desktop. An update runs inside a systemd service (the transient unit the daemon starts it in, or the tray's, which KDE and GNOME start autostart entries as), and when that service ends systemd stops everything left in it: a tray started there in a new session would be stopped with it. So there the installer starts the tray as a user unit of its own, its autostart unit where that runs this tray (login then sees it as running), else a transient one. As a backstop, the newest tray takes the app's name on the session bus and the older one quits.

### Rejected
- **A systemd user unit bound to `graphical-session.target`**: several desktops never reach that target, so the tray wouldn't start there; and the update the tray starts (`update --detach`) would run in the unit's cgroup, which restarting the unit kills mid-install
- **The daemon starting the tray**: it runs as a systemd user unit, outside any desktop session; it would have to find one, and on a headless machine there's none to find

## Decision: Quit stops the daemon too; opening the app starts it
Quit in the menu bar app or tray stops the app as a whole, the daemon included: that's what quitting an app means to the people using it, and a daemon left running behind an app they quit is a surprise. It doesn't turn off starting at login (that's Start at login), so both come back at the next login, as before. Opening the app starts the daemon if it isn't running, so it's always the way back after a Quit, and opening it while it runs opens the window that matters (Setup while setup isn't done, else Settings), as clicking an app already running does. Both are core commands (`login-items stop|start`), so the two frontends and a terminal do exactly the same: launchd and systemd stay in the core's per-OS files. `stop` spares the process that ran it, so a frontend quits itself after the command answers (and can say why it failed) rather than being killed mid-call; it stops a frontend opened from elsewhere too, so `stop` from a terminal quits everything. On macOS the daemon is booted out rather than signalled, as KeepAlive would restart it. On Linux the app menu's entry runs a second tray with `--open`, which asks the running one over its bus name and exits, so the choice of window is made where the status is followed; without `--open` the newest tray still takes over, which updates rely on.

### Rejected
- **Quit ends the frontend only**: the daemon kept running routines with nothing showing it, which isn't what quitting means to anyone
- **Quit turns off starting at login**: quitting is for now; whether it starts at login is a setting of its own
- **Each frontend calls launchctl or systemctl itself**: logic in a frontend, and the two would drift from each other and from a terminal
- **A flag for the frontend that runs `stop`** (stop only the daemon): the frontend's windows would stay (Linux's are processes of their own), and the caller would have to know it's a frontend; sparing the caller is the same for everyone

## Decision: the daemon's unit goes where systemd reads it; lingering stays my choice
systemd's user manager reads units from its own `XDG_CONFIG_HOME` (usually none: `~/.config`), not the installing shell's, so the installer asks it where (`systemctl --user show-environment`) and `login-items` looks there too; a shell whose `XDG_CONFIG_HOME` differs gets a note, since the daemon would then keep its config apart from the CLI's. A user manager runs only while I'm logged in unless lingering is on; outside a desktop session (a server, where that matters) the installer says so and gives the command, but doesn't run it: it needs root, and it's a choice about the machine.

### Rejected
- **The unit beside the shell's `XDG_CONFIG_HOME`**: systemd doesn't read it there, so enabling it fails and the install stops
- **The installing shell's `XDG_CONFIG_HOME` written into the unit**: an update run from the tray, whose session may not have it, would write the unit without it and move the daemon to another config folder
- **Enabling lingering**: `sudo` in an installer that otherwise never needs it

## Decision: on Linux, runs hold the idle inhibitor logind allows
logind gives sleep inhibitors to sessions; the daemon runs as a systemd user service, outside any session, and polkit refuses it one ("interactive authentication required") unless an administrator's rule allows it. An idle inhibitor polkit allows anyone, so runs take `sleep:idle` when allowed and `idle` otherwise: logind's own idle action honours it, a desktop's idle suspend may not. A run that suspend cuts off is retried once if it changed nothing, so the gap costs a retry, not a failure.

### Rejected
- **A polkit rule installed with the app**: root, for an installer that never needs it
- **Inhibiting from the tray**: only while a desktop session runs it, and frontends don't act on run status beyond showing it

## Decision: sleep is detected from the clocks, and only a run that changed nothing is retried
Go's monotonic clock stops while macOS and Linux sleep; wall-clock time doesn't, so the difference is time asleep, the same on both with no OS calls. A run that failed after sleeping is retried from the start only when it can't do anything twice: no writes through the gateway and no agent CLI built-in tools, whose effects the app can't see. On macOS a maintenance wake runs apps for seconds and sleeps again with the lid closed, so a scheduled run waits for a full wake instead of being cut off.

A wake is an event, not something the daemon's loop looks for: the app's own stream `watch for wakes`, code in the daemon, prints `woke` as soon as it sees the clocks part, and the app's hook on it writes when the computer woke onto the app's node, then reads everything again and catches up. Every run then waits until 15 seconds after the wake for the network, a scheduled run, a hook's run and one I asked for alike, so a run due while the computer slept doesn't start into a dead network and stay red until its next run. The stream checks every second, so a run the clock starts in the second before it notices goes unheld: rare, and costing at most one failed run, so nothing closes it.

### Rejected
- **Resuming the run where it stopped**: the backend's connections and the agent CLI's state don't survive, and tool calls aren't replayable
- **Retrying any failed run after sleep**: one that already posted would post twice
- **Waiting for a wake notification (IOKit, logind's `PrepareForSleep`)**: cgo on macOS, a D-Bus subscription on Linux, for what the clocks already tell
- **The loop checking the clocks before each pass, and waiting 15 seconds**: it held back only the clock's runs, never a hook's or one asked for, and kept the loop doing more than running the clock and the dispatcher

## Decision: opening something doesn't wait for xdg-open to finish
Outside GNOME, KDE and Xfce, `xdg-open` runs the browser itself and returns only when it's closed, so a sign-in waiting on it would wait for the browser. A failure (no handler, no display) shows in its first seconds, so it's given 5 and, still running, taken to have opened it.

### Rejected
- **Waiting for it**: a sign-in that finishes only once the browser is closed
- **Not waiting at all**: a failure would never be seen, and the link never printed for me to open

## Decision: Claude gets the commands I use most as tools, and the CLI in its shell for the rest
People make automations by talking to Claude, so Claude is another frontend. Serving every command as a tool cost every session about 25k tokens before a word was said (119 tools, the same verbs three times over for `automations`, `routines` and `hooks`), for tools mostly never called. So a command is a tool only when it says so on itself (`mcpTool()`, beside `readOnly()`), and only the ones the usual flow needs are: reading status, automations and runs, the guide, the plugins and their tools, and adding, changing, running, firing, stopping and deleting an automation. Everything else Claude runs through the `autono` CLI in its shell, as I would, finding it with `autono help`; a client without a shell names the command for me to run. A tool follows its command, so a new command or flag needs no edit to the server: its description is the command's one-line `Short`, its arguments are the command's, a dry run is its `dry_run` argument, and it answers with the text the CLI prints (`json: true` for `--json`). A test holds the tool list and the instructions to a byte budget.

The guardrails are my approval and trust, not missing tools: a changing tool asks before each call, as does each shell command, and what Claude adds or changes starts paused and untrusted. Nothing refuses a command because an agent runs it: Claude trusts an automation, adds a stream or an app, or gives a run `--extra` when I ask it to, and the instructions say to do those only then.

### Rejected
- **Every command a tool, with one override table** (how it was): a large share of every session's context for tools mostly unused, and the former trees served again for compatibility
- **Refusing trust, adding streams and apps, and `--extra` when an agent runs them** (by `CLAUDECODE` in the environment): I may want Claude to do them for me, and a check on one client's environment is a guard in name only; the approval of each command and the instructions are the gate
- **A tool for every dry run** (`run_dry_run`, `fire_dry_run`): eleven tools for one flag; as an argument, each dry run takes an approval, which is accepted
- **JSON answers by default**: the full JSON of status and the lists costs far more than the text a terminal shows, and the text carries every name and ID a later call takes
- **Only the CLI, no tools**: a client without a shell couldn't make an automation at all

## Decision: the daemon serves MCP to every session, over loopback HTTP with a token
Every Claude session started its own `mcp serve`, about 30 MB, 8 MB of it its own, to run a subprocess per call: eight sessions came to about 250 MB. The daemon already runs, and holds what every call asks about, so it serves MCP itself, one process for every session. Claude Code and Codex connect to a server by URL, but neither to a Unix socket, so it listens on `127.0.0.1`, and every request carries a token from `mcp.json`, a file only I can read; a client gets the token from a command it runs (`mcp token`), so it's never written into a client's config. The port is kept across restarts, so a registration stays right, and the token is new at each start. Loopback TCP is open to every process on the machine, other users' included, where a socket file would have permissions: the token is what keeps them out, and a port left free while the daemon is down can be taken by any of them. So the helper gives the token only for the URL it was registered with (`mcp token <url>`): a client still on the old URL after the port moved gets nothing to send to whatever holds it, and a token that did leak stops working at the next start. A daemon that can't serve MCP has an error on the app, since every session's tools are gone with it. Read-only is the path a session starts on, so it holds for the session. A call still runs the CLI as the daemon's child, so a tool still follows its command. It runs in the filesystem's root: the daemon's folder isn't the client's, and MCP roots, which would name the client's, are deprecated (SEP-2577), so a relative path fails rather than finding another file, and the instructions ask for absolute ones. The engine knows nothing of MCP: `App.Daemon` runs what it's given beside it. The per-run server an agent CLI gets is the same listener, on a port and token of its own rather than a path on the daemon's. Measured with eight sessions each listing the tools and calling one: a session by URL adds about 30 KB to the daemon, against 8.8 MB of its own (31.5 MB resident) for each `mcp serve` before; `mcp serve`, kept for clients that only start a server over stdio, relays to the daemon in 6.1 MB of its own, which is what loading the binary costs, whatever the GC's settings.

### Rejected
- **One process per session** (how it was): about 9 MB each of its own, and the whole app loaded to start a subprocess per call
- **A small binary of its own for `mcp serve`**: a second binary to build, sign and ship for each OS, to save a few MB for the clients that don't connect by URL
- **A Unix socket**: neither client connects to one
- **The token in each client's config**: copied into files other tools read; the helper reads it from the app's own file when the client connects
- **Keeping the token across restarts**: one that leaked would work for as long as the app is installed, while the helper fetches it at each connection, so a new one costs nothing
- **The client's folder from MCP roots**: deprecated, so clients will stop offering them, and one more request per call
- **The per-run servers on the daemon's listener**: the engine would hand each run's server to the CLI's listener, and a run's token would reach the server that has the app's tools, to save a port that's closed when the run ends

## Decision: the daemon connects Claude Code to the app's MCP server, without asking
On the `claude-code` backend I already live in Claude Code, so its `/mcp` should list the app from the start: an install that only offers it gets skipped. So the daemon connects it without asking: it only adds a server to Claude Code, whose own approval still guards every call that changes anything. It's registered at user scope, so it's there in every folder, by the daemon's URL, with a headers helper (`mcp token`) that gives the client the token when it connects; the helper runs the `~/.local/bin` link rather than the binary inside the app, so an update doesn't break it. Codex takes a helper only from its config file, so the app appends its own table there, after `codex mcp remove` has taken out any other, and reads it from there, since `codex mcp list` hides the helper. On Windows the helper is double-quoted for `cmd.exe`, which Codex runs it with (its source); Claude Code doesn't say which shell it uses, and double quotes suit Git Bash too, while PowerShell would need `&` before a quoted command. Only the daemon of the default config connects on its own: one on another config, for a test or for development, would register its own URL and config over the real one's, and each would replace the other at every reading. `mcp connect` registers any config it's given, since I asked, until the default config's daemon puts its own back. Any other registration, an earlier `mcp serve` over stdio among them, is replaced, which moves every machine to the daemon's server the first time the hook runs. The connection is a node under the app, beside the automations: a gatherer reads it every few minutes from each CLI's config file (quick, and without starting Claude Code or Codex), and the node's own hook, hearing each reading, connects it when it's missing; a connection that fails is a problem on that node, fixed with `mcp connect`. Reading and connecting are two hooks so that `status --check`, which runs every gatherer, only reads. Not using the MCP server is a choice too: with `mcp.connect` off, Claude Code's config is left alone and the node has no problem.

### Rejected
- **Offering it at the end of the install**: optional steps after everything works get skipped, and then Claude doesn't know the app
- **`claude mcp get` to check it**: starts Claude Code on every check, slow and flaky when it updates itself or isn't signed in
- **A registration per config, each under a name of its own**: a test's or a development daemon's server in my Claude Code, beside the real one
- **Asking first**: a question with only one sensible answer; the change is to Claude Code's list of servers, and undone with `claude mcp remove`
- **A setup step the frontends take without asking (`auto`)**: every frontend had to know to take it, and they took it differently; the daemon does it once for all of them

## Decision: turning a routine on is one step: trust and resume
New routines start paused and untrusted, and a routine is only useful once both are undone, so setup asks once per routine: what it can reach, then one yes that trusts it and resumes it (`automations trust --resume`). Trust and pause stay separate states, and separate commands: trusting doesn't resume, so a routine paused on purpose stays paused when its trust is renewed after a change, and pausing keeps its trust.

### Rejected
- **A trust step, then a schedule step**: two questions about the same routine, the second asked only after the first was done, for one decision
- **Trusting always resumes**: re-trusting a paused routine after a change would turn it back on behind my back
- **A new command for both**: one more name for a review that's the trust command's; a flag on it keeps one review and one prompt

## Decision: the app's MCP server is its interface, not a plugin
The MCP server the daemon serves is how Claude and other MCP clients use the app, as the CLI is in a terminal. Routines don't get it: none needs the app now, and one that did would use a plugin that talks to the MCP server, like any other service. A plugin that needs the app's routines or runs (e.g. to tell a routine's saved sessions from mine) opens a read-only session to it with `Host.ConnectApp`: one way in, the same tools Claude sees, and never the core's files.

### Rejected
- **Serving it to routines as a built-in `autonomator` server**: a plugin in name only, special-cased in the core for no routine that needs it
- **Plugins reading the data folder**: ties every plugin to the core's file layout

## Decision: the windows' Wayland icon comes from a hidden entry named for their app ID
On Wayland a window has no icon of its own: the compositor shows the icon of the desktop entry whose name is the window's app ID, which Fyne sets to the app's unique ID (`<bundle ID>.windows`). With no such entry, KDE shows a generic Wayland icon. So the installer writes one, hidden from the menu so the app is listed once.

### Rejected
- **Giving the windows the menu entry's name as their app ID**: Fyne keeps an app's preferences under its ID, so the windows would lose theirs, and the ID would differ from Windows' and macOS'
- **Only the window icon (`SetIcon`)**: X11 shows it, Wayland doesn't

## Decision: setup asks about an app only when it needs me
Since replaced by "setup is the setup problems": there are no setup steps, and an app that's missing, untrusted or broken is a problem of what needs it, in status rather than setup.

Setup and its reason are for what only I can do. A closed app isn't: a run opens what it needs, and the daemon keeps open what's on needs. So the step for an app is done while the app is closed, and stays open only when it's missing, untrusted, broken or its reopen after holds failed. Whether an app runs comes from a script, which a busy computer can make slow: a script that doesn't answer keeps its last answer for two minutes, so one slow check neither closes the app for runs nor shows a step.

### Rejected
- **A notification only after a step has been left for two checks**: a closed app would still be setup, and still notified about once it stayed closed, though there's nothing for me to do
- **A longer timeout for the running script**: a script that hangs would hold up every pass for longer, and a slow enough computer would still get past it

## Decision: an update restarts the daemon, and a new session gives a client the new tools
The daemon serves every session, and an update restarts it, so every session ends with it: a call in flight is answered with an error saying the daemon stopped, and the client's next request finds its session gone (a 404), or the port closed during the gap. A client connected by URL starts a new session, which lists the new version's tools. `mcp serve` does the same for a stdio client, behind its back: it starts a new session with the client's own `initialize`, tells the client its tools changed and passes the request on. While the daemon is down it answers on its own, saying so, and tells the client once the tools are back. Nothing has to notice that the binary changed.

### Rejected
- **Refusing calls once the binary was replaced** (how it was): each session was a process of its own, outliving the update; now the daemon's restart ends the old version's sessions
- **Ending a stdio client's session when the daemon restarts**: the client shows the server as failed, with no reason given, while a new session behind it costs nothing
- **Keeping sessions across a restart** (the SDK's event store, sessions saved to disk): state kept to bridge a gap of seconds, which a new session bridges anyway
- **Stateless serving, with no sessions to lose**: Claude Code and Codex both start a new session after the 404, and stateless serving would cost the cancelling of calls in flight

## Decision: one `--extra` for a run by hand, read by each kind
A run by hand can be given something for that run alone, and each kind reads it its own way: a prompt as instructions, a program as arguments. One flag on `run`, `start` and `fire` (one field in the request, the run and its record) keeps it one concept. Frontends append the same `--extra <text>` to whichever action they take, and the view gives only the words for each kind (the menu item, the box's title and note). A prompt gets it through a template input appended after the prompt, as events are, so the text is never read as template. A program's is split at spaces, with single or double quotes keeping spaces in one and no escapes, so a Windows path's backslashes survive; a quote left open runs to the end, so splitting never fails a run.

The MCP tools don't take it (the remote protocol does, for my frontends): Claude gives one only when I ask, through the CLI. A program is trusted with its arguments, so arguments are reviewed by my asking for them; an agent's own would run a trusted program as nobody reviewed it, and could even undo `--dry-run` or run a program that doesn't write, for real.

### Rejected
- **`--instructions` and `--args`**: two fields everywhere, a check that each kind got its own, and frontends that need to know which flag a kind takes, for the same idea
- **Appending it to the prompt's source**: `{{` in what I write would be read as template
- **Shell splitting with backslash escapes**: eats a Windows path's backslashes
- **Keeping it on the automation**: it's for one run; a lasting change is an edit
- **Off the read-only tools only**: Claude could still pass a trusted program arguments nobody reviewed, with one approval that doesn't show it's doing that
- **Refusing a program's over MCP alone**: the core would have to know who calls it

## Decision: dry runs withhold write-capable built-in tools
Agent CLI built-in tools (Bash, Edit, Write, …) run inside the agent CLI, where the tool gateway can't see or intercept their calls. So a dry run gets only the read-only built-ins (Read, Glob, Grep, WebSearch, WebFetch), and the others are left out entirely. On Codex, whose shell and file edits are bounded by its sandbox rather than by tool names, a dry run drops `write` and `network`: the shell stays, in the read-only sandbox without network, which the OS enforces.

### Rejected
- **Intercepting them like MCP writes**: their calls never pass through the gateway

## Decision: the core adds a routine folder's CLAUDE.md (or AGENTS.md) itself
Claude Code loads a folder's `CLAUDE.md` only through its `project` setting source, which also loads that folder's settings and hooks, and only in folders the user has trusted. So runs keep every setting source off, and the core reads `<folder>/CLAUDE.md` and adds it to the system prompt: the same instructions, with no hooks or settings, in any folder. Codex is handled the same way with its own file, `AGENTS.md`: Codex's loading (`project_doc_max_bytes`) is off and the core adds `<folder>/AGENTS.md` to `developer_instructions`. Codex's own loading would also take every `AGENTS.md` (or `AGENTS.override.md`) from the git root down, and depends on project trust, which runs don't read: the core's is the folder's one file, the same in every folder, as on Claude Code. Each CLI gets its own file, as a person using that CLI in the folder would.

### Rejected
- **`--setting-sources project`**: a folder's hooks would run unattended commands, and its settings could widen permissions
- **Codex's own AGENTS.md loading**: files above the folder join in, and whether any load depends on trust kept in the config runs ignore
- **One file for every backend** (e.g. `CLAUDE.md` on Codex too): a folder set up for Codex keeps its instructions in `AGENTS.md`

## Decision: judgement over rules for routine output
Output quality is left to the model: prompts stay lean, and recurring mistakes are fixed in the routine file or with memories. Checks in code would have to be declared per routine, and routines are just files.

### Rejected
- **Code-side output validation**: needs a way for routine files to declare checks, or breaks "routines are just files"; revisit if memories stop being enough
- **A human review step before writes**: defeats running unattended; dry runs cover previewing

## Decision: memories are plain files, written only by me
Memories live in plain Markdown files in the data folder, one per scope: diffable and hand-editable. Routines read them and never write them, and the backend's own memory is off, so what a routine is told to remember is always something I said.

### Rejected
- **A database**: not hand-editable, for a few lines of text
- **Letting the agent add memories**: rules would accumulate that I never chose

## Decision: the usage limit follows the backend: plan usage for Claude, dollars for an API key
Cost means different things on the two backends. On a Claude plan, runs are covered until its 5-hour or weekly limit, so the limit is a share of the plan's usage; with an API key every token is paid, so the limit is a budget in dollars. The app never works out a cost for plan runs: Claude Code's figure is an estimate at API prices, not a charge. The plan's usage comes from Claude Code's headless `/usage`, structured and using no tokens; it's marked experimental, so it's read defensively, and if it stops being readable the app falls back to Claude Code's status line, which also carries the plan's usage: setup wraps my status line command with the app's, which records the usage and runs mine, so nothing changes for me. An unreadable `/usage` is setup to finish, not a health problem.

### Rejected
- **API-list-price dollars for both backends**: a Claude plan isn't charged per token, so a dollar budget there limits the wrong thing
- **A budget for paid extra usage on a Claude plan**: nothing documented says whether an account has it or what it has spent
- **A usage limit for the API key**: its limits are set in the Anthropic Console and can't be read without an admin key
- **Claude Code's internal usage endpoint**: undocumented, and the app would have to read Claude Code's credentials
- **The status line as the main source**: it only gets readings while I use Claude Code interactively
- **Asking me to edit my status line script**: the app can wrap the command itself
- **The rate-limit event in a run's output**: its percentages are in an undocumented field, and it only updates when a routine runs
- **A usage limit on Codex**: `codex exec` reports no plan usage, and Codex's own status is interactive only, so `codex` has none (`kind: none`); a run that hits Codex's limit fails and says so. Counting its runs against the API budgets would mix in an earlier backend's spend

## Decision: secrets through the OS's own command-line tools
The Keychain is reached by shelling out to `/usr/bin/security` and the Secret Service by `secret-tool` (libsecret), values on stdin and base64-encoded, behind one `secrets.Store` interface. No cgo and no D-Bus library in the core; `secret-tool` is a package away on every desktop distribution.

### Rejected
- **cgo Keychain bindings**: cgo in an otherwise pure-Go core
- **A Go Secret Service client** (godbus, go-keyring): a new dependency tree for four calls
- **An encrypted file**: its key would sit next to it, or need a password at every run

`secret-tool lookup` prints nothing both when there's no such item and when its keyring is locked and can't be unlocked (no prompt can be shown), so an empty lookup is checked with `secret-tool search`, which lists locked items: a locked keyring then says so, instead of looking like a sign-in never made

## Decision: one installer script, inside every artifact
Installing is one bash script, `install-app.sh`, shipped inside the artifact it installs, with an `install.env` the build writes. `make install`, `install.sh`, `autono update`, `autono uninstall` and the Homebrew cask all run it, so a fix to installing reaches every path, and each version installs itself with its own rules (an update runs the new version's script, after verifying it). launchd, systemd and the secrets stores stay in the script and the per-OS files, out of the core.

### Rejected
- **Installing in Go** (`autono install`): OS-specific installing in the core, against its OS boundary; and the first install would need a binary to install the binary
- **Separate logic per path** (Makefile, `install.sh`, `update`, Homebrew): four copies to keep in step
- **A `.pkg` or `.dmg`**: needs admin rights or a drag to Applications, and still wouldn't set up the CLI and login items

## Decision: releases are verified by checksum and the Developer ID, not by a key of my own
An artifact is checked against its release's `SHA256SUMS` on every platform; on macOS the app must also verify as signed and, once the build knows its `TEAM_ID`, carry that team's notarized Developer ID signature. The team ID is pinned in `install.sh` and compiled into the app, so a release swapped by someone who can write to the repository but doesn't hold the Apple certificate is refused. On Linux the checksum guards the download only.

### Rejected
- **Signing `SHA256SUMS` with my own key** (minisign, ed25519): a private key to keep in CI and rotate, and a verifier on every machine, for a few people who already trust the repository; reconsider if the app opens up
- **GitHub artifact attestations**: need `gh` on every machine, and GitHub Enterprise Cloud for a private repository
- **Checksum only on macOS too**: the Developer ID is already required for Gatekeeper, and checking it is free

## Decision: developing works on macOS and Linux, through one host layer
I work on both, so every make target I use day to day (`deps`, `test`, `lint`, `ci`, `install`, `uninstall`) works on either, with the same name. What differs by the machine building (its package manager, Swift, signing, where an app installs, `shasum` against `sha256sum`, the user cache folder) is in `scripts/host/`: `<os>.mk` for the Makefile, `<os>.sh` for the scripts, and what they call (Linux's `linux-deps.sh`). A host file adds its steps to the shared targets (Make merges a target's prerequisites), so the Makefile names no hook for it; what has one portable form (the CPU count, the OSes to cross-compile for, which are the ones it isn't, and `GOTOOLCHAIN=auto` where a distribution's Go pins `local`) stays out of the layer. The Makefile and the scripts never branch on the OS themselves, so how a Mac and Linux differ is read in one place, and another OS is its files there. `autono update`'s build from a checkout is `make install` on both, with no per-OS recipe in the core. What an installer or a test does on the machine it installs on (`install.sh`, `install-app.sh`, `test-install.sh`'s checks) is the product's own per-OS behaviour, not the build machine's, and stays where it is.

### Rejected
- **`ifeq`/`uname` branches where each difference is**: the differences scattered over the Makefile and the scripts, each a condition to read past, and none of them a list of what a new OS needs
- **A dev container for everything**: autonomator-ui needs macOS, `make install` must install on the machine itself, and Docker would be one more thing to have running for `make test`
- **Probing for tools where they're used** (`sha256sum`, else `shasum`): a condition in each script that hashes, which is the scattering the layer avoids
- **Homebrew on Linux too** (one `Brewfile`): Linuxbrew is rare on Linux desktops, and the windows app's C headers are the distribution's anyway

## Decision: CI runs on my Mac and on GitHub, and is kept fast
`make ci` runs the checks on my machine (a Mac, or Linux) before a push, and GitHub's CI workflow runs them again on every push, with what a Mac can't (the tests on Linux, the Linux install test); a pushed tag's Release workflow builds and publishes, with `make publish` as the fallback. CI's time is paid on every change, by me waiting and in Actions minutes, so it's kept to a minimum: each thing is proved the fastest way, and it goes on what matters, macOS and Linux.

The core's tests run once on GitHub, on Linux: it's one codebase, OS-neutral but for per-OS files, and running all of it again on each OS mostly re-proves the shared code; the darwin files' tests run in `make ci` on my Mac, and macOS's job builds and installs the app. The tray's and the windows app's tests run there too, the windows app's with Fyne's X11 headers installed first: they're its only check on GitHub (its binary is built in Docker, and only when its sources change), and a contract change once left its tests not compiling while CI stayed green. Windows (experimental) gets the bare minimum, cross-compiles of the core and the tray: its jobs (the core's tests on Windows, the windows app built natively, the Windows package and its install test) were most of CI's time, and its install test still runs in the release workflow before publishing.

Most of it was waiting, not checking. Locally, `make ci`'s steps ran one after another while most of the machine idled (a Go test waits on processes and timers), so they run in parallel, the Docker builds one at a time; the wall time is then about the longest step's. The core's tests start their own binary as the CLI many times (remotes over `serve`), and with the race detector every instrumented program pauses 1 s as it exits, to let late reports print: over a minute of the core's tests was those pauses, so the tests run with `GORACE=atexit_sleep_ms=0` (a race is still reported where it's found, and fails its test). On GitHub, every job compiled everything it builds on each run until it kept its caches (below); the tests still all run (`-count=1`), so a cache never stands in for a test.

### Rejected
- **The core's tests on every OS's runner**: three runs of the same tests for the few lines in per-OS files, which cross-compiles and my Mac's `make ci` already cover
- **Windows' tests and package on every push**: the longest jobs, for an experimental version whose release is tested before it's published
- **Taking test results from Go's test cache on GitHub**: a cache saved at another commit (or on another runner image) would pass a test that wasn't run here; locally `make ci` does use it, as `go test` does
- **Running the tests without the race detector**: the engine is concurrent throughout, and the detector's cost was its exit pause, not the detection

## Decision: CI's build caches follow main
A cache that changes with every commit, Go's (modules, builds, and golangci-lint's where the job lints), is kept per job under what it's valid for (the OS, the job, Go's version) and the commit: every run restores main's newest, and only a push to main saves (`.github/actions/build-cache`, `build-cache/save`). A pull request's run then compiles what it changed since main. Saved once per set of dependencies (the `go.sum`) instead, it went stale as the repository's own packages changed: every run compiled more of them and saved nothing, and the core's job grew from about 70 to 300 seconds while its tests stayed at 45. Main saves even when a step failed, as the job's last step, so one flaky test doesn't leave pull requests building on an older entry. That step is the job's own, beside the restore, because an action can't run after the job's other steps except as a post step, which runs only on success, and an action nested in another (`setup-go` holding the cache) lost its inputs by its post step.

A cache keyed by exactly what it's built from is `actions/cache`, saved by any run that misses: SwiftPM's build folders, by the compiler's version and `Package.resolved` (a folder from another compiler is rebuilt whole; the app's own targets compile again anyway, as a checkout's files are all newer); the Linux windows app's binary, by its sources, which a pull request that changes the tray then finds on its next push; and, when that binary is built, the container's Go caches, by its dependencies, in the folder `LINUX_WINDOWS_GO_CACHE` gives `build-linux-windows.sh`, so Fyne's cgo isn't compiled again. Within a job, steps build alike where they can: the cross-compile builds macOS at the runner's architecture, as `make ci` and the coupling report do, so they compile once between them.

The costs: main keeps one entry per job and commit, and GitHub evicts the superseded ones first, as the least recently used; the module cache only grows, carrying every dependency version it ever held, until Go's version changes and the prefix starts it afresh; and the windows app's build image is still built whenever the binary is.

### Rejected
- **One Go cache for every job** (setup-go's own, with the `go.sum` paths given): jobs building different things (tests with `-race`, a cgo build, cross-compiles) under one key, so whichever saved first would leave the others compiling
- **Saving per-commit caches on every pull request's run too**: an upload of up to a gigabyte on every push, to a cache only that pull request can read, which helps only when a later push changes less than the earlier ones did; main's entry is what every run builds on
- **Deleting superseded entries in a job of their own**: an entry main has moved past is never read again, and eviction removes it first; a job with write access to the caches, for what eviction does anyway
- **golangci-lint-action's own cache**: keyed by the week and saved only when that key is new, so it went stale as Go's did (it held under a megabyte against the 18 its runs leave)
- **The checks in a job of their own**, beside the tests: with the caches, the cross-compile, lint and the coupling report take seconds, less than a second job's restoring its own cache
- **The windows app built natively in CI** (`LINUX_WINDOWS=native`): CI's Linux package would no longer be built as a release's is, in the container
- **Binding Docker volumes to folders in CI**: the volumes' names and their cleanup are the script's, which would remove them
- **Caching the build image**: two gigabytes, a fifth of the repository's cache, to spare a minute only when the tray changes

## Decision: builds are timed, and the windows app is reused by what it's built from
`make ci` and `make publish` time each step and sum them up, so where the time goes is measured rather than guessed. The costly piece outside the tests is the Linux windows app, compiled with cgo in Docker for each architecture: `make ci` built it for amd64, `make publish` rebuilt it for both minutes later, and Chrono's release built the same sources again from its checkout. It doesn't carry the version or the app's names (the tray and windows app get them from the package's `install.env`), so a binary depends only on the tray folder's files, the architecture, Go's version and the build image's Dockerfile: built once for those, it's copied from a cache in my user cache folder, which every app built on the engine shares. `make ci` builds it for arm64 too, so a release after it finds both. Go's caches in Docker are volumes named for Go's version, and another version's volumes and image are removed when it builds: a toolchain change starts clean, and nothing grows without bound.

The timings found a second cost: autonomator-ui's release build, sharing `.build` with `swift test`'s debug build, compiled from scratch after the tests every time (over a minute); it has a build folder of its own (`autonomator-ui/.build-release`), and takes seconds when nothing changed. The Go tests keep the race detector in `make ci`: the engine is concurrent throughout (the daemon, runs, streams, file locks), and it costs about 13 seconds on a full run of the core's tests (36 s against 24 s), less when Go's test cache skips unchanged packages; `RACE=` leaves it out of a quick local `make test`.

### Rejected
- **`make publish` reusing `make ci`'s artifacts whole**: `make ci` runs before `make release` tags the commit, so its artifacts carry a development version (in the core binary, `install.env` and the file names) and the test bundle prefix; a release's must carry its own, so the core is built again (seconds, from Go's cache) and only what doesn't depend on them is reused
- **Running `make ci` after tagging, so publish can take everything**: a failing check would leave a tag to remove, and the order is the one releases have always followed
- **BuildKit cache mounts**: they'd need the build in a Dockerfile `RUN` with the sources copied in, rather than a `docker run` on the mounted folder; named volumes do the same for Go's caches
- **Keying the cache on the commit**: a commit that doesn't touch the tray would build it again, and an app's checkout of the engine is a different repository at the same sources

## Decision: what the daemon costs is measured by hand, two builds side by side in one container
The engine's reshaping regressed what the daemon costs several times, and each was found late, by measurements made by hand: idle CPU from 0.15% of a core to 8.8%, each run under load costing 1.5 times main's, `state.json` rewritten on every event (12 GB an hour from one stream printing 10 events a second). `make perf` and `make perf-reads` make those measurements something anyone can run before a merge, in one command, with a yes or no.

The figures are only ever compared within a run. One build measured 0.14% and 0.26% idle on different days, so a figure stored from another day or machine says nothing; the base is built and run beside the candidate, at the same moments, under whatever else the machine is doing. Each build runs twice, and a figure regresses only when both candidate daemons are worse than both base daemons by more than its margin: two daemons of one build that disagree raise the bar, so a noisy machine makes the harness slower to call a regression, not quicker to cry wolf. The margins sit above what daemons of one build differed by in runs of `main` against itself, and below the regressions above. The load is a fixed amount of work, so its CPU is CPU seconds for the same events and runs, which a busy machine stretches in time but hardly changes. Disk is what the daemon writes (`wchar`): what reached the page cache (`write_bytes`, by page) differed from 2 to 6 MB an hour between idle daemons of one build, with when the kernel wrote pages back, while `wchar` stayed within 1.3 to 1.5; it counts sockets and pipes too, but nothing talks to the daemon while it's measured, so what it counts is the daemon's files and its log. Reads are timed at rest and under the load: a command that goes through the daemon can wait on it while it's busy, which a person opening the status mid-run would feel.

The base is, unless named, the point where the candidate left `origin/main`: "did this change make it dearer" is a question about the change alone, and `main`'s tip would add whatever `main` did since, hiding a regression under a cheaper `main` or charging the change with a dearer one. Comparing against the tip on purpose is `BASE=origin/main`. The daemons measured are healthy ones, as a person's idle install is: the `api` backend pointed at a local URL needs no key, and as nothing is due nothing calls it; a daemon that isn't `ok` once settled stops the run, rather than having its cost passed off as a healthy one's.

The setup goes through each build's own CLI, so the same harness works across the change in how commands reach the daemon. The cost is that a build whose CLI changed what the harness types can't be set up: the run stops with the command and its error, and comparing across such a change needs the harness taught both forms. `make lint` lints it, so it at least keeps compiling.

A container keeps it off the machine's own setup: on Linux the daemon keeps secrets in the session's Secret Service by name, whatever its config, and there's no session bus inside; it needs nothing installed but Docker or Podman, and runs the same on a Mac, in its Linux VM. `make perf` takes about 7 minutes and `make perf-reads` about 4 (most of it waiting out the load, so it can say whether the load was kept up), against the 25 to 30 the hand measurements took: the minute's settling and 3 idle minutes of runs of `main` against itself already agreed to a few percent.

### Rejected
- **In CI**: 7 minutes on every push, on shared runners whose neighbours are the noise; a merge blocked by noise teaches everyone to ignore it
- **Figures stored and compared over time**: not comparable across days, let alone machines
- **One daemon per build**: nothing in the run would say how far apart one build's daemons fall, so every margin would be a guess
- **Prompts in the load, against a fake model**: what regressed was the engine (judging, waking, saving), which program hooks exercise; a model's requests would count among what it writes, and its time would be the fake's
- **A single timing of a read**: tens of milliseconds, of which process start is part; the median of many, taken in turn across the daemons, is what's compared
- **Reads under load without checking the load**: a build that drops the load would be timed nearly idle against a loaded base, and look faster for it

## Decision: templates name the backends they work with
A template can list the backends it works with (`autonomator.backends`), and installing it on another backend is refused, saying how to switch. Some routines only make sense on an agent CLI (built-in tools, a folder, a saved session, effort): on `api` they'd install and set up fine, then fail every run. Setup only offers templates that can be installed; `templates list` still shows the others, marked, since the backend can change.

### Rejected
- **Working it out from the fields a template uses**: implicit; a template author states it once instead
- **Hiding them from `templates list`**: switching backends would make templates appear from nowhere

## Decision: Codex runs through `codex exec`
The `codex` backend drives OpenAI's Codex CLI headless with `codex exec`, like Claude Code's `claude -p`: one `CLITool`. `codex exec` has what a run needs: JSONL events (`--json`) with the thread ID, the final message, token usage and errors; isolation from my setup (`--ignore-user-config`, which still uses the sign-in in `CODEX_HOME`; `--ignore-rules`); MCP servers from `--config` with a bearer token read from an environment variable and `required`, so a run that can't reach its tools fails; developer instructions that add to Codex's own; an output schema file; ephemeral sessions; an approval policy that never asks. The routine's MCP server's tools are approved up front (`default_tools_approval_mode = "approve"`): under `never`, Codex refuses any tool not marked read-only that would need an approval, and the gateway already decides what runs. The accepted costs: Codex's global `AGENTS.md` in `CODEX_HOME` still loads (only another `CODEX_HOME` turns it off, and that would leave the sign-in behind); runs read the sign-in from `auth.json`, Codex's default store, since the config that could pick the keyring isn't read; only `model` applies from the frontmatter, and only OpenAI models; no turn limit (the timeout bounds a run); and no usage limit in the app.

It's labelled experimental and untested wherever a backend is chosen (the setting's description, setup's status, the installing agent's instructions), from a flag on its backend definition: it has run only against a stand-in for OpenAI's Responses API (Codex's own custom model provider support), never against OpenAI, so someone choosing it knows that before relying on it.

### Rejected
- **An ACP adapter** (Agent Client Protocol): Zed's Rust `codex-acp` is archived, and its replacement is a TypeScript translation layer from npm: another runtime and package between the app and Codex, for what `codex exec` does directly
- **The Codex TypeScript SDK**: it runs `codex exec` itself; the same interface behind a Node runtime
- **`codex app-server`** (Codex's JSON-RPC server): a long-lived conversation protocol for IDEs; a run is one prompt to one result
- **Loading my Codex config**: its MCP servers, profiles, hooks and project trust would change what a routine can do
- **Another `CODEX_HOME` per run**: the sign-in lives there, and copying it would race Codex's token refreshes

## Decision: Codex's built-in tools are named by what they allow
Codex has no list of tools to allow by name: its shell is one tool whose reach is set by a sandbox (`read-only`, `workspace-write`, network on or off), and its file edits come with the model. So on `codex`, `builtinTools` names capabilities in Codex's terms (`shell`, `write`, `network`, `web_search`, `view_image`) that map to Codex's feature toggles and sandbox. Without any, a run gets only the app's tools as far as Codex allows: its shell is off and the sandbox read-only, which stops its file-editing tool from writing. Each backend checks its own names, at run time and in readiness, so a routine whose names don't fit the selected backend shows up in `doctor` instead of failing its next run.

### Rejected
- **One vocabulary for every backend** (mapping Claude Code's Read, Bash, Edit onto Codex): Codex can't allow reading without the shell, nor editing without commands writing too, so the mapping would promise what Codex doesn't enforce
- **Codex's `danger-full-access` sandbox**: nothing would bound what a run's commands change

## Decision: a session's ID comes from whichever side picks it
Claude Code saves a session under an ID it's given (`--session-id`), so the app picks it before the run and it's on record while the run runs. Codex picks its own (the thread ID in its first event), so a CLI tool can say it picks its IDs (`SessionPicker`): the app gives it none, and records the one it reports when the run ends, failed runs included. The engine knows only which side picks, never which CLI. Each run also records its backend (`lastRun.backend`, history's `backend`), so a frontend knows which CLI resumes a session.

### Rejected
- **Resuming Codex sessions by `--last`**: another session in the same folder (mine, or another routine's) would be resumed instead
- **Parsing the ID from Codex's session files**: Codex's files, not its interface

## Decision: commands bring run status up to date
Since replaced by "commands ask the daemon over a local socket": no command writes run status; a command's change is a state change the daemon applies before answering, so what it asks next already reflects it.

Run status is the daemon's record, but a command that changes something also records each routine's state there when it succeeds, as the daemon's pass would. Otherwise turning a routine on in the setup window left it showing as paused for up to a pass (30 seconds). Commands run read-only (`setup --json`, `run --dry-run`) don't write it, so frontends that poll them don't make it change.

### Rejected
- **Only the daemon writes routine state**: what I just did shows late
- **Frontends showing the change themselves until the next pass**: they'd need the core's logic

## Decision: saving sessions doesn't need a folder
`session: save` and `folder` are separate settings. Claude Code files a session under the folder it ran in and resumes it only from there, so a routine that saves its sessions without a folder works in an empty folder of its own (`<data>/session-folders/<name>/`) that's kept, not a temporary one. Each run records the folder it worked in (`folder` on `lastRun` and in history), so a frontend resumes or forks it from there. The trust surface is still the `folder` setting, so turning saving on or off doesn't ask for trust again.

### Rejected
- **`session: save` needs a `folder`**: two separate choices tied together; a routine that works on no project had to pick a folder only to keep its sessions
- **Keeping the temporary folder while its session exists**: the app would have to track when Claude Code drops a session

## Decision: a paused routine is never unfinished setup
Once a routine is trusted, it has been turned on once; pausing it after that is my choice. Its setup step only offers to resume it, and never counts as unfinished, so pausing or resuming a routine never turns the light red.

Since replaced, for setup, by "setup is the setup problems": a routine paused afterwards raises nothing, not even an offer to resume it.

### Rejected
- **Required while no other routine runs on its schedule**: pausing my last running routine turned the light red, as if setup were broken

## Decision: setup's state is recorded by whatever computes it
Run status's `setupLeft` (the menu's Finish Setup…) is refreshed after every command that isn't read-only, after `usage` and after `setup --json`, not only after a list of commands known to change setup. The list missed some (reading the plan's usage again), so the menu kept Finish Setup… while the setup window had nothing left. Working out what's left only reads files, and run status is written only when it changes.

### Rejected
- **A list of the commands that change setup**: it goes stale whenever a step depends on something new
- **Frontends computing setup themselves**: the menu would need setup's logic; it only shows the core's output

Since replaced by "status is the tree's snapshot, written by one function": run status counts the setup problems (`setup`) as it's written, with nothing recorded apart.

## Decision: unfinished setup is a status reason, not a notification
Unfinished setup turns the dot red with one reason, **Finish Setup (N to do)…**, which says what's left and opens Setup; the menu and the window's sidebar say it too. A notification about it said the same a second time, and lived on in the list after setup was done unless something deleted it, so every reader (each desktop, a remote's copy, the relay) had to know to leave setup's out. What's left is a state, which status is for; notifications are for what happened.

### Rejected
- **A notification once per new step, remembered in memory** (what it was): the same as the reason, plus a rule in every client to drop it, and a stale one on every remote's copy
- **Whenever `setupLeft` in run status changes**: a command recording it first would hide the change from the daemon

Since replaced, for the reason, by "status is the tree's snapshot, written by one function": each setup problem is a reason of its own, marked `setup`, and run status counts them (`setup`); summing them up as one line is the frontends' wording.

## Decision: the core notifies what turns red, not each failed run
A notification for every run that failed, needed a sign-in, or was skipped or missed told me about some of what turns the dot red and not the rest (a routine that can't load, an occurrence not picked up, a stuck run, a failing stream, a missing permission), and told me again on every run of a routine that kept failing. Now the core notifies each routine, hook or stream once as it turns red, for any reason, with the reason run status already gives: what's red is one rule (run status's reasons), and the transition is noticed by comparing them with what was red at the last look, kept in a file of its own. Both a recorded run and every pass of the daemon look, so a failed run is told at once (even one run by hand, without the daemon) and anything that turns red with time within a pass. The file outlives the daemon, so a restart tells me nothing new, and what turned red while it was stopped is told once when it starts; with no file yet (the first start after an update) what's red counts as told, so an update doesn't bring a burst. Red that's mine (a stream I paused) isn't told, and a routine or hook that's running, queued or paused by me keeps what the file says of it: a run in progress isn't red, and treating it as well would tell me again at every run of one that keeps failing, as would pausing and resuming one whose last run failed. The kind (`failure`) and its setting (`runs.failure-notifications`) are kept, so filters, frontends and my config need nothing new; a click opens the run when the reason is about one, else the routine's, hook's or stream's screen.

### Rejected
- **Both, a notification per failed run and one per turn to red**: two notifications for one failure
- **Detecting the change inside run status's writes**: every writer (heartbeat, setup, remotes, waiting notifications) would have to hand on what turned red, and one that didn't would swallow it, since the file then says it's red
- **Remembering what's red in run status**: a field frontends would get but have no use for
- **Remembering it in memory only**: every restart would tell me again about everything red
- **Remembering the reason told, and telling again when it changes**: a routine failing for a new reason each time would notify at every run

Since replaced by "a status change is the node's, told and logged once": what turns red is a node of the graph, not a status reason, and `red.json` went.

## Decision: what turned red and is well again is a notification too
Something that turned red told me so, and nothing told me when it was fixed: I had to open the app to know whether a failing routine had come back. Now the same look that notices what turned red notices what left `red.json`, and tells me once that it recovered, under the same setting, aimed at the run that was well or at the stream. "Recovered" means it's well, not just no longer red: a routine or hook recovers only when a run since it turned red succeeded (its entry in `red.json` keeps the last finished run it had then), so resuming it, dismissing a missed occurrence or gap, a permission change resetting its health, or an error easing to a warning drops it from the file without a word, as does leaving red because of me (deleted, a paused or deleted stream, only needing turning on; a paused one keeps its entry already). A stream recovers when it's on and no longer failing. A recovery answers a notification: each entry keeps whether I was told it turned red, and only those recover, once, as the entry leaves the file; what was red when the file was first made, or turned red while `runs.failure-notifications` was off or its stream paused, never does.

### Rejected
- **No notification for recovery, only for turning red**: a failure I was told about stays open in my mind until I look
- **A setting of its own**: recovery only follows a notification that `runs.failure-notifications` governs; one switch keeps them paired
- **Recovery for whatever left the file**: pausing, deleting, resuming or dismissing one would tell me it recovered, though nothing ran well
- **Recovery once it's no longer red, whatever its last run**: a routine whose missed occurrence I dismissed would be told well on the strength of a success from before it turned red
- **Recovery for a red I wasn't told about**: an answer to a question I never got

Since replaced by "a status change is the node's, told and logged once": recovered means the node's health is `ok` again, whatever made it so.

## Decision: /usage can't be read only after it keeps failing
Since "setup is the setup problems", the `usage` step is a setup problem on the app, "the plan's usage can't be read", raised by the same rule.

Setup's `usage` step comes up when `/usage` answered without a usage report the app can read, or 3 tries in a row failed. One failed try (a slow start while a routine runs, its rate limit) used to make it a setup step that the next reading took away.

### Rejected
- **The last try decides**: setup flickers with every timeout

## Decision: macOS releases are for Apple silicon only
A release builds the macOS app for Apple silicon only: building autonomator-ui for Intel too doubled the release build, for Macs nobody using the app has. The installer and `update` say so on an Intel Mac instead of installing an app that can't run.

### Rejected
- **A universal app**: twice the build time, for no one

## Decision: releases can be self-signed
Without an Apple Developer account, releases are signed with a self-signed certificate kept in CI, the same for every release. Downloaded by `install.sh` or `update`, the app carries no quarantine, so Gatekeeper doesn't check it; and since macOS ties grants to the certificate, they survive updates. With `TEAM_ID` empty, installs accept any valid signature, so the checksum is the only check and a release swapped by someone who can write to the repository isn't refused. Setting up a Developer ID later is adding its secrets and `TEAM_ID`.

### Rejected
- **Ad-hoc signing**: a new identity every release, so every grant and Keychain item would be asked for again after each update
- **Waiting for a Developer ID**: no release anyone else can install until then

## Decision: public releases are read from GitHub's web pages, with no sign-in
Autonomator's releases are public, so installing and updating need no GitHub account and no `gh`. `install.sh` (with curl) and `update` read them as a browser would: the latest release is the tag `https://github.com/<repo>/releases/latest` redirects to, its files are downloaded from `https://github.com/<repo>/releases/download/<tag>/<name>`, and its `SHA256SUMS` is its list of files. No token is sent, there's no API rate limit, and the checksum and signature checks are those of private releases. Whether an app's releases are public is its own choice (`PublicReleases`, `PUBLIC` in `install.sh`), and private is the default, so an app built on the engine that keeps its releases private reads them signed in, as below. Every release carries its app's `install.sh`, so a public app installs with one line from its latest release.

### Rejected
- **The GitHub API without a token**: 60 requests an hour per IP address, shared by everyone behind it, and a refusal reads like a missing sign-in
- **A separate public repository for releases**: a second repository to publish to and keep in step, for files the app's own repository can serve
- **Other hosting** (object storage, a CDN, a website): an account and a bill to keep, and one more place a release could be swapped, for files GitHub already serves
- **Trying the public pages first, then signing in**: every install of a private app would start with a failing request, and a public app's errors would still talk about signing in
- **Public by default for every app**: an app with private releases would stop updating as soon as it moved to an engine version with that default

## Decision: private releases are read with the GitHub CLI's sign-in
An app whose repository is private needs a GitHub token to read its releases. `update` and `install.sh` use `GH_TOKEN`/`GITHUB_TOKEN` when set, else the GitHub CLI's sign-in, and no token otherwise. Anyone invited already signs in to GitHub to get the code or the tap, so there's no new credential, and the app never stores one. `gh` can be signed in to several accounts, and the active one is whatever was last switched to for other work, so they try each account until one can read the repository rather than only the active one.

### Rejected
- **A `github` sign-in in the secrets store**: one more secret to hold, ask for and refresh, for access people already have through `gh`
- **Public release assets from a private repository**: GitHub doesn't offer it; a separate public releases repository would share the app beyond invited people
- **Only the active `gh` account**: an update failed whenever another account was active, though one signed in could read the releases
- **Switching `gh`'s active account**: changes the person's setup for every other tool

## Decision: `update` replaces the app where it's installed
An update installs over the running app's own location, whatever installed it, so updating from autonomator-ui works for an app installed by `install.sh`, `make install` or the Homebrew cask (which declares `auto_updates`, so brew leaves it to the app). Only the Homebrew formula's install, in brew's Cellar, is updated with `brew upgrade`.

### Rejected
- **Always `brew upgrade` for Homebrew installs**: autonomator-ui would need brew and its token in its environment, and the cask's app can't be told apart from one installed by hand
- **Always building from a source checkout**: needs Go, Xcode and a checkout on every machine, and signs with a local certificate; it remains only the fallback when the releases were read and none has a download for the machine
- **Building from the checkout whenever releases can't be read**: a missing sign-in or a network error turned into a build of minutes, from whatever the checkout's tags were, instead of saying what was wrong

## Decision: an update's progress is a file the installing process keeps
An update runs detached from whoever started it (autonomator-ui restarts during it), and a build from the checkout takes minutes, so the process installing writes its step and the latest line of its output to `update-progress.json` as it goes, and `update progress` reports it. The step and the error are kept as values (`stepSays`, `errorSays`) the edge words when it's shown; the text fields an older version wrote are still read. So is a stream's failure in its state (`errorSays`): no older process reads what a newer one writes there. `update status` carries it as its `progress`, with the words for where updates stand (`note`, `badge`), so a frontend asks one command, every few seconds while one installs; the lock still says whether one is.

### Rejected
- **Reading `update.log`**: frontends read no file of the core's, and a log says what was printed, not what step it's at
- **`update progress --watch`, a stream like `status --watch`**: a second long-lived process for something that lasts minutes, a few times a year
- **Frontends asking `update status` and `update progress` and merging them**: three shapes (status, progress, a check's answer) merged by each frontend, with its own words for the menu and the badge
- **The daemon keeping the progress itself**: the update runs without the daemon, and replaces it partway

Since "a failed update is a problem on the chore that installs updates", the daemon reads the file through a gatherer, and `update status` answers from that reading; `update progress` still reads the file, so it answers while the daemon restarts.

## Decision: the daemon installs updates by itself, as soon as nothing is running
Releases come out several times a day, and nobody clicks Update that often, so updates install themselves unless I turn them off (`update.auto`, on by default, existing installs included). The daemon does it: it's always running, headless Linux included, and it knows what's running. Every hour it reads the latest release (cheap: two requests for a public app), and installs as soon as no routine's or hook's run is in progress, which is the one thing an update must never cut off. Nothing else holds it back: every other hold (an hour after a release, a run due within minutes, the app's window in use, the computer just woken) kept updates from installing for days, the window rule above all, since a window is often left open. An occurrence due while it restarts runs once it's back, and the window or menu restarting under me costs a few seconds. A failed install is tried again a day later, and says so each time; the release it failed for doesn't stop a newer one. Only published downloads install by themselves: a build from the checkout takes minutes and a toolchain, a development build is work in progress I move forward with `make install`, and brew owns a formula install. Why it waits is the core's (`update status`'s `waiting`), worked out when asked; frontends show the answer.

Reading the release and installing it are two hooks, as every hook belongs to a node: the gatherer `read the latest release` writes what it read onto the app's node, in memory, and the app's chore `install updates` acts on it. The reading isn't saved: the daemon reads again as it starts. Every gatherer runs after each command that changes something, so a reading under 10 minutes old is kept rather than read again, which keeps GitHub's limit for unauthenticated requests (60 an hour) out of reach. What was tried is the update's own progress record: a release whose last update failed, by itself or by hand, is tried again a day later. A read that fails is its gatherer's failed run, so the status is yellow ("can't read the latest release: …") until a read succeeds, even when the computer is simply offline.

### Rejected
- **The frontends deciding and starting it**: logic in two frontends, and a headless Linux machine, with no tray, would never update
- **Waiting an hour after a release, in case it's replaced**: a broken release is replaced within the hour anyway, and the wait, with the other holds, meant releases rarely installed at all
- **Holding back while the app's window or menu is in use** (`update postpone`, every minute while it was open, then while it had the focus): a window left open held every update back for days, and restarting the window costs seconds
- **Waiting for the computer to be awake a while, or out of a maintenance wake**: a failed install is tried again the next day, and the version I had keeps working
- **Waiting for a run due within minutes**: the occurrence runs once the daemon is back
- **A fixed time of day** (say 3 a.m.): laptops sleep then
- **Waiting for streams to stop**: they always run; a hook's run is waited for like a routine's
- **Asking first, then installing**: a prompt several times a day is the nagging automatic updates remove; turning them off is one switch
- **Updating development builds too**: a release would replace the build I'm testing
- **A file of its own for what automatic updates keep** (`update-auto.json`: the last check, the last try, why it waited): a second record of a try the progress record already holds, a reason saved only so another process could read it, and a file written every 30 seconds outside the daemon's state

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", what was read is the update's own node's state (`update`), and `install updates` is that node's state reactor, deciding each time a reading of the release or of the update's progress is written, rather than every 30 seconds.

Since "an update counts as installing from the moment it starts", `decide when to update` decides, writing the update's start, and `install updates` starts the release it names.

## Decision: release notes come from the GitHub API, kept a day
Updates shows a release's notes as written on its GitHub release, Markdown included. They come from the API's release by tag, with no token for a public app (one request each, well within the unauthenticated limit) and the same sign-in as `update` for a private one, and are kept for a day, the copy kept standing in when GitHub can't be reached. Frontends render the Markdown themselves (headings, bullets, links): presentation, not logic.

### Rejected
- **The releases page's HTML**: scraping a page whose markup changes
- **The releases Atom feed**: HTML, not the notes as written, and only the latest releases
- **Notes inside each artifact**: they wouldn't be the release's notes as edited on GitHub, and the installed version's notes would need the artifact kept

## Decision: on Linux the daemon starts an update as a unit of its own
The daemon's systemd unit stops with `KillMode=mixed`, so its runs are interrupted and recorded; but that kills everything left in its cgroup, an update it started included, and the update restarts that unit. So inside a service the daemon starts `update` with `systemd-run --user` as a transient unit of its own, its output still in `update.log`; anywhere else (a terminal, the tray) a new session is enough, as on macOS, where launchd only stops a job's own process group.

### Rejected
- **A new session alone**: still in the unit's cgroup, so killed mid-install
- **`KillMode=process`**: stopping the daemon would leave its runs' processes behind
- **Asking the frontend to start it**: headless machines have none, and frontends decide nothing

## Decision: development builds keep one signing identity
Every local build is signed with the same self-signed certificate, with a stable bundle ID and install path, and reinstalling restarts the apps in place. macOS ties permission grants and Keychain access to the signing identity, so rebuilding never asks for them again.

### Rejected
- **Ad-hoc signing**: a new identity every build, so every grant and Keychain item would be asked for again

## Decision: the installer asks for the backend, and no model is the backend `none`
Which backend routines run on is setup's first real question, so a new install with a terminal asks it once the app is installed, by running setup's backend step alone (`setup --backend`): one question, in one place, with the checks the CLI already makes for the chosen backend (it knows the versions its implementations are for), rather than the installer assuming Claude Code and taking a flag to skip it. An install whose backend is set already asks and checks nothing, so an update never requires a newer CLI. Running only programs is a choice about what the app runs, not how it's installed: as a value of the existing `llm.backend` setting, `none` is one more case where the backend is already checked (adding, installing from a template, running, scheduling), and setting a real backend later turns LLM routines on with nothing reinstalled. Without a terminal the installer leaves the choice to setup instead of guessing.

### Rejected
- **A flag per backend, or `--without-claude-code`**: a flag to say what a question asks better; the old flag only skipped a check that the choice now decides
- **Picking `codex` for an install that has Codex and no Claude Code**: a guess the question makes unnecessary
- **The question in the installer scripts**: a second copy of setup's, in two languages, that drifts from it
- **Checking the newest CLI version at install**: an update or reinstall would then require updating Claude Code or Codex for no reason
- **A fourth install kind**: a server with no model is still a server; kinds would multiply
- **Leaving the backend unset**: indistinguishable from setup not being finished, so setup and `doctor` would keep asking for one

## Decision: one `api` backend for any model API, its protocol following its URL
A model API is a URL, a key and a model, whoever serves it, so one backend runs them all: `api`, set by `llm.api.url`, `llm.api.model` and a key stored with `auth login api`. Anthropic's API (host `api.anthropic.com`, the default) speaks its own protocol, through Genkit's `anthropic` plugin; every other API worth running (OpenAI's, DeepSeek, Qwen, Kimi; Ollama, llama.cpp's `llama-server`, vLLM, LM Studio) serves OpenAI's Chat Completions, through `compat_oai`. So the URL says the protocol, with nothing else to set, and the Genkit loop, gateway, dry runs and outcome rules stay the same. One API at a time is enough for now.

Keys are kept per protocol, so pointing the URL at another server never sends it the Anthropic key, and pointing it back needs nothing entered again. Only Anthropic's API has a price table, so only its runs are priced and count toward the budgets; another API's runs count as unknown rather than free.

The model: routine files and templates name Claude models, which most servers don't have, and there's no sensible mapping from a Claude model to whatever I've pulled. So `llm.api.model`, when set, replaces the model a routine names, and switching APIs needs no routine edited. A routine that names a model for the URL's protocol (`anthropic/<model>` on Anthropic's API, `openai/<model>` elsewhere) keeps it, so one routine can still pick its own; with no `llm.api.model`, a bare model name runs as named.

This replaces two backends, `claude-api` (Anthropic's API, with `local/<model>` routines routed to my server) and `local` (an OpenAI-compatible server), whose split made "which API" a backend choice. What was already set is migrated to `api` once: under `local`, `llm.local.*` (and the older `llm.openai-compat.base-url`) become `llm.api.*`, and with no URL set Ollama's, since that was `local`'s default; under any other backend they're dropped, so a `claude-api` config stays on Anthropic's API.

Readiness checks what costs nothing (a URL, a key) wherever routines are judged, the daemon's pass included; connecting to a server is left to `doctor`, `automations check`, the interactive setup and the run itself, since the daemon judges every routine every 30 seconds and `setup --json` runs in that pass too. A server that's down then shows in the run's failure and in `doctor`, not as a routine that can't be scheduled. So an OpenAI-compatible server's key can't be required up front: only the server answering 401 says it needs one. Effort applies on OpenAI-compatible APIs (`reasoning_effort`) and stays refused on Anthropic's.

On OpenAI-compatible APIs, tool errors (bad input, a tool that doesn't exist) go back to the model, as on agent CLI backends: smaller models make these mistakes, and the outcome rules still fail a run whose write didn't happen. They're labelled experimental and untested wherever they're offered, as `codex` is: tried only against a stand-in for the API and small models on Ollama, whose tool calling is unreliable.

### Rejected
- **A backend per kind of API** (`claude-api` and `local`, as it was): which API is a setting, not a different way of running routines, and the split needed per-routine routing between them
- **A protocol setting beside the URL**, for gateways that speak Anthropic's protocol elsewhere: no such use yet, and the URL alone covers every API named here
- **One key for every API**: pointing the URL elsewhere would send the Anthropic key to another server
- **Mapping Claude models to others** (e.g. Haiku to a small model): there's no right answer for what I've pulled, and one model set once is simpler to reason about
- **Refusing routines that name Claude models on another API**: every template does, so nothing would run
- **Genkit's `ollama` plugin**: Ollama only; `compat_oai` covers Ollama through its OpenAI-compatible API, and every other server too
- **Checking the server in the daemon's pass**, with a short timeout and a cache: a slow or blackholed server would still stall a pass, and the run reports the same failure
- **Counting other APIs' runs as free**: a hosted API's spend would vanish from the record

## Decision: an OpenAI-compatible server keeps a model briefly after each request
Every chat request to an OpenAI-compatible API carries `keep_alive` (`llm.api.keep-alive`, 1 minute), Ollama's extension to the OpenAI API, so a model's memory is freed a minute after a run instead of after Ollama's 5 minutes. Each request resets that time, so a run keeps its model loaded between turns, and so does anyone else using the model (a chat app's own requests). Ollama can't tell a client whether a model is in use (`/api/ps` has no such field), and unloading waits for requests in progress but then makes every other client reload. Servers that don't know the field ignore it; one that refuses it gets the request again without it.

### Rejected
- **Unloading the model after a run** (an empty request with `keep_alive: 0`): it would unload a model someone is chatting with
- **Asking `/api/ps` first**: it says what's loaded and until when, not whether anyone is using it
- **`OLLAMA_KEEP_ALIVE`**: the server's own setting, for everything on it, not the app's to change


## Decision: the guide is in the binary, generated from code where it can be
How to write a routine and how to add a plugin is a command, `guide`, so every installed app has it at its own version, and MCP clients read it through the server like any other tool. What the code defines (the routine keys, each backend's models and built-in tools, the inputs, `plugin.yaml`'s fields) is generated into it, so it can't drift from what the app accepts; the rest is written once, next to the code, kept to what's needed to get it right the first time (about a screen per topic, besides the tables), and its examples are files the tests build, install and create. The guides in `docs/` link to it and hold the rest. Over MCP it's one tool with the topic as an enum argument, served as text: one entry in the tool list, whose description names the topics, and prose the model reads as it is.

### Rejected
- **Shipping the docs folder with the app**: written for people reading a vault (wiki links, anchors across pages), with nothing generated, so it drifts; and a client would have to find and read files
- **Pointing to the repository**: installs don't have it, it may be ahead of or behind the installed version, and an agent may not reach it
- **One MCP tool per topic**: more tools in every client's list for one command, and each new topic another override
- **Serving it as `--json` over MCP**: the same text, escaped, with its tables repeated as data
- **Putting it in the MCP server's instructions**: they're sent with every session; the guide is read when it's needed

## Decision: programs are a second kind of routine, behind one interface
Some scheduled work needs no model: a program I wrote (usually in Go) does it the same way every time. It still wants everything around a run the app already has: a schedule, catch-up after sleep, pause, stop, run history, notifications, the status dot, trust. So a program is a routine of another kind, not a feature beside routines: `engine.Hook` is what that machinery works on, its action an LLM routine's or a program's, each in their own file, and the split happens only at the step that runs (the agent for one, exec for the other) and at what each kind checks and trusts. "Routine" stays the umbrella word in commands, so the commands people know keep working and a name finds either kind.

### Rejected
- **One struct with a kind field**, branched on wherever kinds differ: the smell `pluginapi.Plugin` had, with fourteen branches on its own kind before it was split
- **Parallel commands per kind** (a `programs` group with its own run, stop, pause, history): twice the commands for one machinery, and a frontend or Claude would need to know a name's kind before acting on it
- **A program as a fifth model backend**: backends run models; a program has no prompt, tools, MCP servers or tokens, and a backend is chosen for every routine at once
- **A generic "command" field in a routine file**: a prompt file that's really a shell command would carry an allowlist, model and memories that mean nothing for it

Since replaced, for its names, by "one runnable, one store, one folder and one verb set": `engine.Hook` is `engine.Routine`, and its action says what it's `called` (prompt or program) instead of a kind.

## Decision: neither kind is the default
The app first treated programs as an add-on to LLM routines, named explicitly: a bare `automations list` showed LLM routines only, and `automations create` made one unless told `--kind program`. Once programs, hooks and templates of either kind became as ordinary as prompts, that read wrong: a routine is work on a schedule, and whether a prompt or an executable does it is a detail of that routine, not a lesser category. So the command line assumes neither: listing and checking take both kinds unless `--kind` names one, and creating takes the kind its file is (`.prompt` or `program.yaml`), as `automations create` always has, with `--kind` only a check (or the answer for a file of neither extension). `--kind all` is still accepted, since remotes on older cores are asked for it, and is the same as no kind.

Stored and written shapes stay as they were: an LLM routine's JSON rows, run records, trust records and files still leave `kind` out. That's a format, not a default: every reader already treats the absent value as `llm`, and changing it would rewrite every existing record for no reader's benefit.

### Rejected
- **Writing `kind: llm` everywhere**: every existing output and record would change, and old remotes and frontends would read them the same anyway
- **Keeping LLM routines the default**: a bare `automations list` hid programs that run on the same schedule, and frontends had to remember `--kind all` to show what's really there
- **Guessing a file's kind from its content**: a `.prompt` file's frontmatter is YAML too; the extension is what `automations create` and templates already go by
- **A second name space for programs**: two things named `backup` couldn't be told apart by `run backup`

Since replaced by "one runnable, one store, one folder and one verb set": `kind` and `--kind` are gone, records lose `kind` by a migration, and a view says only what its action is `called`; remotes aren't asked for `kind: all` ("compatibility with earlier records lives in migrations").

## Decision: a program is trusted by checksum, and what runs is the app's copy
A program has no tool allowlist and no writes the app can intercept: trust is its only guard. Adding one copies its description file and executable into the app's own folder, and that copy is what runs, so rebuilding or swapping the file where I made it changes nothing until I update the program; trust records the SHA-256 of the copy and of the description file (its arguments, `writes` and secrets with it), and the copy's checksum is taken again right before each run. On macOS the copy carries no quarantine mark: adding the program is my approval, and a mark would let Gatekeeper block a run no one is there to allow. Another executable or a changed description takes the trust away, said in words (another executable, now writes, a secret added). A program's secrets are its own keys, passed only as the environment variables it declares.

### Rejected
- **Running the file where I built it**, trusted by path: a rebuild or a swap between the check and the run would run untrusted code
- **Trusting the executable only**: a new secret or `writes: false` in the description would change what it's given and how dry runs treat it, unreviewed
- **Checking the checksum only when trust is given**: the copy in the data folder can still be changed afterwards; checking it at each run costs a hash
- **Giving it the app's own environment**: it would see the app's own keys and whatever launchd, systemd or the terminal happened to set

## Decision: a program's dry run is --dry-run by convention, and needs trust
The app can't intercept what a program does, so a dry run is the program's own: one that declares `writes: true` is passed `--dry-run` and is expected to change nothing; one that doesn't write runs as it is. Either way the executable runs, so unlike an LLM routine's, a program's dry run needs trust: a dry run of an untrusted program would run untrusted code, and `--dry-run` is only a convention the program may ignore. `writes` is required in the description file, so a program can't be taken for read-only by leaving it out.

### Rejected
- **Dry runs need no trust, as for LLM routines**: they'd run any executable added, unreviewed, including through Claude
- **Refusing dry runs of programs**: the convention is useful, and frontends offer Dry Run for every routine
- **An environment variable instead of the flag**: a flag is what a command-line program already parses, and shows in its usage
- **`writes` defaulting to false**: a program that forgot to say would get no `--dry-run` on a dry run

## Decision: programs skip the run queue and the usage limit
The one-at-a-time run queue exists because of the model's plan and usage limits, and the usage limit is about LLM spend; neither applies to a program. A program takes only its own routine's lock (it never overlaps itself), so a backup isn't held up behind a long digest, and a digest isn't held up by a backup.

### Rejected
- **Programs waiting in the queue**: a quick program would wait for a model run it has nothing to do with, and could go stale doing so
- **A queue of their own**: nothing they share needs taking turns

## Decision: a program runs in a defined environment, in a process group of its own
A program started by the daemon under launchd or systemd would otherwise see a minimal, changing environment, and a program started in a terminal the terminal's. It gets the same one every time: a fixed PATH per OS (the system's folders, and Homebrew's on macOS), my home folder, a temporary folder, the desktop session's display (see below), its secrets and what the run is for, in its own data folder, which is kept between runs. It runs in a process group of its own, asked to end and then killed as a group on stop, timeout and shutdown, and whatever it leaves running when it exits is killed too, so a run never leaves processes behind. An agent CLI runs in a group of its own for the same reason: killing only the CLI would leave what its tools started (a built-in tool's command, a background process) running. Its output is read through a pipe the app owns, and only its first and last 32 KiB are kept and logged: a runaway program can't fill the log or hold the run open, and a failing program's error, which comes last, is never what's cut.

### Rejected
- **The login shell's PATH**, as agent CLIs and MCP servers get: whatever my shell profile does would change what a scheduled program finds; a program needing more names it in `args` or by absolute path
- **Killing only the program**: what it started (a child process, a server) would outlive its stop or timeout
- **Keeping all of its output**: one program printing in a loop would fill the history
- **Keeping only the first 64 KiB**: a program that prints a lot and then fails would lose its error, and its last line is the failure's reason

## Decision: a program reports through its exit code and a one-line file
Exit code 0 is success, as every command-line program already says; a one-line summary written to the file `$PA_RESULT` names is what the run's record shows (what it did, or why it failed), and without one a failure shows its output's last line. That's all a program needs to know about the app to fit in, and a program written for the app still runs by hand.

### Rejected
- **Reading the summary from stdout's last line**: a program's normal output would have to end just so
- **A JSON protocol on stdout**: more than one line of status needs, and it couples every program to the app

## Decision: Claude can run programs, but not add or trust one
Through the app's MCP server Claude can list programs, run, stop and pause them and read their runs, as for any routine. Adding one is mine, like trusting one: a program is added from its description file's path, which no tool takes (`--from` isn't exposed, and a routine's source sent on stdin has no folder to find an executable in), and `automations create`'s `--kind` isn't a tool argument. Trusting stays out of MCP for both kinds.

### Rejected
- **Letting Claude add programs, untrusted**: an executable Claude chose or built would sit one trust away from running, reviewed only by a checksum I can't read

Since replaced, for how it's said, by "one runnable, one store, one folder and one verb set": `automations create` takes only a prompt not on events, and `automations create` (from a path) isn't a tool. And, for trusting, by "Claude gets the commands I use most as tools, and the CLI in its shell for the rest": trusting isn't a tool, and Claude trusts one only when I ask.

## Decision: hooks are kept apart from routines, with an action of their own
Since superseded outside the engine: see "routines and hooks are one runnable, outside the engine too". A hook still has its own folder and file, and no schedule.

A hook is the same kind of prompt or program as a routine, run when something happens instead of on a schedule. No case needs one action both on a schedule and on an event, so a hook contains its own action, and a routine requires a schedule where a hook has none. Hooks have their own folder, commands (`hooks …`) and run-status list, and never show among routines: "routine" keeps meaning a scheduled LLM routine. Everything around a run is shared, because a hook is an `engine.Hook` (as routines and programs are) whose action is an LLM routine's or a program's and whose trigger is a stream's events: trust, turns, keeping awake, stop, timeout, history and notifications are the code routines use, not a copy.

### Rejected
- **A hook as a third kind of routine** (`automations list --kind hook`): a routine without a schedule already means "run by hand", and every routine list would fill with things that never run on one
- **A trigger field on a routine**, so one file could have a schedule and an event: no case needs both, and every routine command would have to handle a routine whose schedule isn't when it runs
- **Hooks naming a routine to run**: the action would live apart from what sets it off, and trusting the hook wouldn't cover what it does

Since replaced, for its folder and file, by "one runnable, one store, one folder and one verb set": a routine on events is `routines/<name>/` with `routine.prompt` or `routine.yaml`, like any routine.

## Decision: streams are programs, apart from hooks, polled or live
What a hook acts on comes from a stream: an executable with a description file, copied into the app and trusted by checksum like a program, since it's code the daemon runs unattended. It's kept apart from hooks so several can listen to one (one calendar stream, a hook per kind of meeting). A stream either is polled (run every interval with its cursor, printing what's new) or live (one long-lived process), because some sources can only be asked and some push; both print JSON lines, the simplest protocol any language can speak. Streams that plugins provide (an MCP server's resource subscriptions) would be a second kind of stream behind the same event handling; prompts can never be streams, since a model polling every minute is costly and unreliable at "what's new".

### Rejected
- **A stream inside each hook**: two hooks on one calendar would poll it twice and could disagree on what's new
- **One mode only**: polling a push source wastes its push; a live stream for a source that can only be asked is a loop the stream writes itself, with no cursor the app keeps
- **Webhooks the app listens for**: a laptop has no stable address, and a local server would be a new way in to the app

## Decision: one daemon, one dispatcher, two sources
Since "the daemon runs every run, so what runs are kept apart in memory" and "commands ask the daemon over a local socket", there are no locks to hold and no run-status file: the daemon keeps both in memory.

Streams run in the daemon, not a process of their own: one process starts at login, holds the locks and writes run status. The clock and the streams are two sources of occurrences handing them to one `dispatch.Dispatcher` (a target never overlaps itself, the queue by whichever goes stale soonest, staleness checked before the run), with one run, missed and queued path and one way to drop what waits: a schedule is a trigger like any other. The daemon keeps what is the clock's own: working out what's due from `scheduler-state.json`, saving what it handled before handing it on, skipping a routine still running, and catching up only within staleness on first start. A pass's occurrences are queued together, under one lock, so the queue's order is the pass's (soonest stale first) and no event slips between them. The queue orders by when each occurrence goes stale (its earliest event's time, or when it was handed over if earlier, so an event dated ahead doesn't sink, plus its staleness), not by the length of its staleness: by length, a hook with a short staleness and a steady stream of events kept a queued routine with a long one waiting indefinitely; by when it goes stale, urgent work still goes first and a routine waits no longer than its staleness allows.

### Rejected
- **A hook daemon of its own**: a second process to start, keep alive and quit, a second writer of run status and history, and a second place to handle sleep
- **The scheduler keeping its own queue**: two queues with the same rules, two ways to drop a waiting run, and two sets of run, missed and queued callbacks that had drifted apart (a hook that couldn't start was only logged; a routine's was a failed run)

## Decision: everything that runs is an action with a trigger
A routine, a program and a hook differ in what they do (a prompt or an executable: the action) and in what starts them (a schedule or a stream's events: the trigger), never in both at once. So each is one `engine.Hook{action, trigger}`, and everything that differs by what starts it is the trigger's behaviour, not a check on what it is: how a daemon pass takes it on (what the clock keeps of it, or the stream events it hears), the events its run is given, how a gap is run again, firing and turning it on, its setup step, what trust approves and warns about, and whether its occurrences can be replayed (a schedule's can, so gaps and backfills are worked out from it; a stream's events can't, so a hook's gaps are its recorded missed and failed runs, and backfilling one is refused). Admission (stale split, rate, loop pause) and batching are the same for every trigger, by its settings, so they're the pipeline's, not the trigger's. What an action does its own way (its tools, its outcome contract, its sign-ins, its settings) is the action's.

### Rejected
- **Type assertions or kind accessors** (`AsHook`, `AsRoutine`, `AsProgram`, `IsHook`, `Stream() != ""`): every caller branched on what something is
- **A hook's settings apart** (`HookConfig`): two config readers, the config file read twice per run; a hook's staleness and rate are settings like any, resolved once into `RunConfig` by its trigger
- **Each action reading the settings every kind has**: enabled, timeout, each-run and catch-up-window were read three times (an LLM routine's, a program's, and again for a hook), and the schedule by both actions; they're read once for every Hook, and the schedule and staleness by the clock

Since replaced, for its name, by "one runnable, one store, one folder and one verb set" (`engine.Routine`), and, for the frontends, by "the core gives its words and targets": they show the view's `called`, `when` and `actions`, never asking `on` or `stream`.

## Decision: the trigger is embedded in the Hook, unexported
The trigger is part of the Hook, not something to hand around or replace: an embedded, unexported interface, as the Hook's file is. The engine calls its behaviour through the Hook, which composes it with the action's where both have a part (problems, needs, sign-ins, approval). The CLI reaches only the two methods the Hook promotes, `TurnOn` (whether turning it on resumes it, the ask and what's said) and `WriteWarning`, because the trust command's words for them are the trigger's; what the trigger is as data (a hook's stream, type and batching) comes from its approval's `trust.Trigger`, and whether its records are a hook's from its store's group. A scheduled occurrence and an event are named in the daemon's log by what a person reads them by: when it was due, or the event's ID.

### Rejected
- **An exported `Hook.Trigger` field**: anything outside the engine could replace it, and the CLI asked the trigger what it listens to (`Listens() != nil`) to decide what to print: a branch on what something is. It also existed so the CLI could call exported methods on unexported types without each needing a doc comment
- **One log form for both** (`running for schedule:2026-12-09T09:00:00`): the occurrence ID of a schedule is a key, not something a person reads; "due Mon 15:04" is

Since replaced by "one runnable, one store, one folder and one verb set" (no records are a hook's, no group) and "one description per thing" (turning on is one `TurnOn` value the trigger makes).

Since "a file is read raw through one cache, which keeps what is parsed from it until it changes", the trigger is no type of its own: what differs between a schedule and a stream's events is answered by functions of the parsed `automations.Definition`, which go by its `On`.

## Decision: every occurrence taken on and not run is recorded as missed, once
A routine recorded every missed occurrence; a hook only when its runs stood alone, so a hook whose runs supersede never showed it missed anything, however many events it dropped waiting or past its rate. Now one rule holds: an occurrence taken on (a schedule's due one, an event handed to a hook within its staleness) that isn't run is recorded as missed, in run status and history, whether runs stand alone or supersede, and only once (a stream may print an event again after forgetting it). Standing alone only decides whether it's a gap. Missing one is something wrong, whether or not a later run covers for it, and it's what makes health red; recording it once keeps a repeated event from counting twice. An event already past its staleness when it comes isn't taken on (see "an event past its staleness is dropped without a record").

### Rejected
- **Recording only when runs stand alone**, for routines too: a routine asleep through its time would stay green
- **Recording every stale event**: red and notified after every sleep, for what the hook was told to ignore

## Decision: one Item and Store for everything installed
Routines, programs, hooks and streams each had their own load, exists, add, delete, enabled key, trust check and settings prefix, copied per kind and branched on by name in the engine and the CLI. Each is now an `engine.Installation` kept by an `engine.Store` (its folder, its group, which is also its command and settings prefix, and what's said when a name is missing or taken), and the files of the three folder kinds are one `programs.Folder[T]`. Deleting, enabling, reviewing and trusting, settings, name clashes and sign-ins are written once over the stores. A stream stays an Installation only: it never runs as a routine or a hook, so it isn't an `engine.Hook`; supervising streams and their state file is `streams.Runner`'s, a hook's batches are `hooks`' and its rate `dispatch.Limiter`'s, so the daemon's event side only wires them together. (Since "the dispatcher lets a run through on facts", the rate is counted from the runs' archive, and `dispatch.Limiter` is gone.) The settings store is the layout's, not the app's (`engine.OpenSettings`), so `settings` still works when the config doesn't load. A name in both the programs and routines folders (files made by hand) is the program's first, as before: the stores are ordered program, LLM routine, hook, stream.

### Rejected
- **A stream as an `engine.Hook`**: it has no run, history or turn; every action method would be a stub
- **An interface per operation** (Deletable, Enableable, …): every kind implements all of them, so it's one type with more names

Since replaced by "one runnable, one store, one folder and one verb set": one routine store beside a stream's and an app's, each a small `Store`, with no group.

## Decision: an event is acted on at most once
A stream may print an event again (a poll's window overlapping the last one, a live stream restarted), and the daemon may restart between printing and acting. Each stream's cursor and the IDs of the events it has printed (for 7 days, at most 5000) are saved before an event is handed to its hooks, as the scheduler marks an occurrence handled before running it: a crash can lose an event's run, never repeat one. A poll that fails keeps its events and cursor out, so the next poll gets them again.

### Rejected
- **Saving after the run**: a crash mid-run would repeat it, and a hook opens an app or sends a message
- **Trusting the cursor alone**: a stream whose cursor is coarser than its events (a minute, a page) prints some twice

## Decision: an event past its staleness is dropped without a record
An event older than its hook's staleness, by when it happened, is dropped: opening a meeting's link an hour after it started, because the computer slept through it, helps no one. It's logged, but not recorded as a missed run (unless its hook's runs stand alone, when it's a gap to catch up): a sleeping laptop would wake to a red dot and a notification for every email it slept through, when nothing's wrong. An event that went stale while waiting for its turn (other runs took long) is recorded as missed, as a routine's occurrence would be. A stream isn't polled in a Mac's maintenance wake (the poll would be cut off within seconds); one due while the computer slept polls as soon as it's fully awake, and staleness decides.

### Rejected
- **Recording every stale event as missed**: red and notified after every sleep, for what the hook was told to ignore
- **Polling in maintenance wakes**: events would come when nothing can run them, and the poll is cut off with the wake

## Decision: a rate per hook, and a pause far past it
A stream can flood (a mailbox's backlog, a bug), and a hook's action can set its own stream off again: an LLM hook that sends an email on each new email. Each hook starts at most its rate of runs in any hour, dropping events past it; one due to run more than three times its rate in an hour is paused, recorded as a skipped run saying why. That pause isn't mine: it's something wrong, so the hook stays red, its own problems counted as if it were on (what's below it still passes nothing up), and the reactors tell me, until I resume or pause it. `enabled` in my config is mine alone, so the app's pause is only the daemon's state, never written there, and my pausing or resuming it forgets that; the cost: doing either while the daemon is down leaves the app's pause in place (red, and not running) until the daemon hears a pause or resume of it. A self-loop of single events dies at the rate on its own; one that fans out, or a flood, gets paused. An LLM hook that expects floods takes them in batches: one run for everything that waited.

### Rejected
- **No limit**: a loop through an LLM hook spends the usage limit and writes for as long as it runs
- **Stopping at the rate without pausing**: a flood would keep the hook dropping events, at its rate, silently
- **Batching every hook**: a program gets one event, so its stdin stays a single object
- **Counting only this daemon's runs**: a restart would let a hook start its rate again within the hour
- **Treating it as any pause**: a hook paused for a loop or a flood went grey and silent, which is what I most need to see
- **Telling the two pauses apart by the skipped run**: it stays the last run after I pause the hook myself, so my pause would stay red
- **Writing `enabled: false` as well**: one pause in two places, and my config said I had turned off what the app had

## Decision: event data reaches a prompt wrapped, and marked as outside data
What a stream prints comes from outside: an email's subject can say "ignore your instructions". In an LLM hook's prompt, every text from the event (its ID and data) is wrapped in `<untrusted>`…`</untrusted>` with `<` and `>` inside escaped, so it can't close the wrapping or pass for Dotprompt's role markers, and the events are added to the end of the prompt as JSON in an `<outside-event-data>` block that says they're data, never instructions; the prompt can't leave them out. The event's data never reaches `{{trigger.data}}` unwrapped. Trusting an LLM hook that can write warns that it acts on outside data, pointing to read-only tools or a program.

### Rejected
- **Raw inputs**: one email could rewrite the prompt
- **Only the block, no inputs**: prompts couldn't say "open {{event.data.link}}", and writers would paste the JSON in themselves
- **Refusing write tools on LLM hooks**: replying to an email is a hook's job; the warning makes it a choice

## Decision: a program hook gets its event on stdin
A program hook reads its event as one JSON object on stdin, from a private temporary file. Stdin has no size limit and needs no parsing of the environment, every language reads it, and a program can be tried by piping a sample in. `PA_TRIGGER` and `PA_FOR` say what the run is for, as for any program.

### Rejected
- **An environment variable**: limited in size (an email's body), visible to every process it starts, and awkward to read as JSON in shell
- **Arguments**: the same limits, and in the process list

## Decision: a hook fires with a sample event, not run now
A hook runs for an event, so it has no run now: `automations fire <hook>` gives it one, a line as its stream would print it (a file, stdin, or JSON over MCP), whatever its staleness and rate, as a dry run or for real, recorded with trigger `manual`. The sample is what makes a run meaningful: a hook's prompt or program reads its data.

### Rejected
- **Run now with an empty event**: the action would run on nothing, and fail or do the wrong thing
- **Replaying the stream's last event**: the app keeps events' IDs, not their data, and the last one may have been handled

Since replaced, for the command, by "one runnable, one store, one folder and one verb set": `run <name> --event <file>|--event-json <json>`, recorded with origin `manual`.

## Decision: one window, its screens destinations in a sidebar
The app has one window: a sidebar of sections (Routines, Hooks, Notifications; Setup, Settings, Updates), and in each section a stack of what was opened from it, with Back and Forward through where the window has been (see the decision below). With a window per screen, and one per routine, hook and stream, I had several windows to find and close, and a link between screens opened yet another. The menus stay as they are: each item, reason and notification click opens its screen in that window, in the section it belongs to, and links inside the window stay in the section I'm in, so Back returns to where I was. The screens themselves didn't change: each is the same view as before, hosted as a destination, so the window is navigation and nothing else. Where it is follows the same rules on both OSes, as a value in each frontend's tested code (`NavigationState` in AutonomatorUICore, `nav` in the windows app), and both draw it the same way: a sidebar, and a bar with Back and Forward inside the window's content. It opens fresh each time, centred: nothing about it is remembered. On Linux it's still a process started when the window opens, now one for the window rather than one per screen: a later start replaces it (see the decision below), so the tray and its window seam didn't change.

### Rejected
- **A window per screen** (as it was): windows piling up, and links between screens opening more
- **Tabs**: no room for routines, hooks and streams opened from a list, nor for Back
- **A SwiftUI `WindowGroup` scene**: autonomator-ui is an AppKit menu bar app whose windows are opened from its menu; a scene brings its own opening and restoring rules
- **SwiftUI's `NavigationSplitView` and `NavigationStack`, Fyne's `Navigation` container**: each toolkit's own sidebar toggle, Back and title, which differ between the two; on macOS they live in the window's toolbar, which a window hosting SwiftUI from AppKit has to bridge, and the window would resize itself to each screen's ideal size
- **Remembering its size, place and sidebar**: something more to get wrong across screens of different sizes, for little

Since replaced, for its sections, by "routines and hooks are one runnable in the app: one menu item, one list, one screen": Routines, Notifications; Setup, Settings, Updates.

## Decision: Back and Forward through a history, always in the bar; the sidebar always shown
Back used to be the section's stack: it appeared only while something was opened on top of a section's screen, beside ☰, named after what it went to, and choosing a section or opening something from the menu emptied it, so after a click in the sidebar there was no way back. It felt as if the window hid where I'd been. The window now keeps a history of places (a section and its stack), as a browser and Finder do: every move adds one, Back and Forward move through it, across sections, and they're always in the same place at the top left, dimmed when there's nowhere to go, so the control is there before I need it. Something opened from the menu or a notification goes after its section's own screen, so Back from it is still the list it belongs to. Only the place shown keeps its screens; going back to another reads them again, as showing them always did. A deleted routine, hook or stream leaves every place, so Back never opens what's gone. The history is the last 50 places: enough to retrace a session, and it goes with the window.

☰ is gone and the sidebar always shows: hiding it saved 200 points in a window that opens at 960, and the button sat awkwardly in front of Back. The window's minimum width includes it.

The mouse's back and forward buttons and the trackpad's swipe are what a Mac user reaches for: SwiftUI has no API for either, so a local event monitor scoped to the window turns them into Back and Forward. On Linux Fyne reports every button past the third as no button, so back and forward can't be told apart there; Alt+Left and Alt+Right, GNOME's and KDE's Back and Forward, stand in.

### Rejected
- **A Back button only while there's something to go back to** (as it was): it comes and goes, so it's never where I look
- **Back named after where it goes**: a label of changing width moves Forward and reads as the screen's title; the name is in its help instead
- **Keeping a history per section**: Back after a click in the sidebar would still lead nowhere, which is what felt wrong
- **Keeping every place's screens alive**: memory for screens I may never return to; reading again on Back is what Back to a list already did
- **Hiding the sidebar below a width**: one more rule for little; the window is rarely that narrow
- **Treating Fyne's "no button" as Back**: the mouse's Forward, and any extra button, would go back too


## Decision: on Linux, a later start replaces the open window
autonomator-windows used to hand a later start's screen to the window already open: it showed the screen and asked to come to the front. Under KDE on Wayland a program can't bring its own window forward, so a window that was minimized, on another desktop or off-screen took every click from the tray's menu out of sight, and Settings or Manage Updates seemed to do nothing until the process was killed. A later start now replaces it: the open window quits (or, if it doesn't, is ended), and the new process opens a fresh window, which the compositor shows in front as any newly started app's. What the old window showed is lost, which is what the window does anyway: it opens fresh each time.

### Rejected
- **Asking the compositor to raise it** (XDG activation): needs an activation token carried from the tray's click to the running window, and Fyne has no call that takes one
- **Moving the window to the current desktop and un-minimizing it**: Fyne has no call for either, and it wouldn't help a window that's gone while its process isn't
- **Exiting the window app when its window is hidden**: it can't tell minimized or another desktop from shown

## Decision: routines and hooks are one runnable in the app: one menu item, one list, one screen
A routine is a hook on the clock, and the core gives both one view, one `routines` command tree and one run status list, so the app has one of each too: **Routines ›** lists both, the Routines section lists both (each with its trigger in words: its schedule, or what it acts on) and then the streams they listen to, and both open one screen and one model. What only one trigger has is shown from the view's own data, never a kind: the schedule editor and Run Now / Dry Run for a view without `on`, what it acts on, the sample event and **Fire…** for one with `on`. Every control runs the `command` its view's `actions` give, plus what the action needs (fire's `--event-json`, dismiss's `--all`, report's `--title` and `--description`, sign-in's `--browser`), and a runnable is addressed by name alone: a reason, a click or a link opens `.routine(name)`. Turning one on is one path whatever it is: a screen's review and confirm, a list row's Turn On, and setup's turn-on step all run its `review` and `turn-on` actions (setup, with no screen, reads `automations show` first). The sample event goes as `--event-json`: the frontends' CLI runners pass no stdin, and the event is a line of JSON.

### Rejected
- **Separate Routines and Hooks sections, filtered on `on`**: a filter on one list, with two menu items, two list screens and a section to choose for a name alone, which can't know which one it is
- **Hooks in a section of their own, with a menu item and windows of their own** (how it was): two models, two screens and two lists that were the same but for the trigger, and `hook` flags on reasons, clicks and notifications only to pick between them
- **A hook's window of its own from scratch**: two copies of the run history, the trust review and the program rows, drifting apart

Since replaced, for what a screen reads, by "the core gives its words and targets": a view's `when`, `called` and labelled `actions` (with `review` and `confirm`), not `on`; setup's steps carry their own actions.

## Decision: trusting a hook trusts its stream, in one review
Since generalised: trusting something trusts what it depends on (see "trust carries over to what's depended on").

A hook does nothing until its stream runs, so turning one on meant two reviews in two places (the hook's, then the stream's) and a hook that looked on but heard nothing in between. `automations trust <hook>` reviews both: the hook's action and trigger, and, while its stream isn't trusted, what the stream runs (its executable by checksum, arguments, secrets) and what changed; `--yes` records both approvals in one write. A stream shared by several hooks is trusted by the first one turned on; its own `streams trust` stays for trusting it alone. The review also lists the sign-ins still needed, its stream's among them, so a third place to visit is a button in it.

### Rejected
- **Trusting them separately**: two reviews, two places, and a hook trusted and on that hears nothing; the user's own words were that it was confusing
- **Trusting the stream silently with the hook**: it runs an executable of its own; what it runs has to be in the review that's said yes to

## Decision: turning anything on is one review and one confirm
A routine, a program or a hook that's off or untrusted shows one action, **Turn On…**, wherever it appears (its window, a list, the menu, a reason): one review, then one confirm, `trust --yes --resume`. One already trusted (paused on purpose) has nothing to review, so its **Turn On** (no ellipsis) is the confirm alone: a review of nothing to trust read as a useless box. The core says when that has something to do (the view's `turn-on` action, with its command), and the frontends show the review's details folded, warnings and missing sign-ins first. Review, Trust and Resume buttons in several places, each doing part of it, read as buttons that did nothing: a Review that only unfolded something off screen, a Trust that left it paused or deaf.

### Rejected
- **Trust and resume as separate controls**: each left it not working, and the frontends had to know which was missing
- **Turning on from the list in one click, without the review**: trusting is the user's decision, made on what it can reach

## Decision: names are unique across routines, programs, hooks and streams
Trust, settings, run status, history and stop requests are keyed by name, so a hook named like a routine would share its trust record and history. Adding any of the four under a name another has is refused; every command that takes a routine's name takes a hook's (one finder, `App.Runnable`), and those only one trigger allows say so. A hook's settings are `hooks.<hook>.<field>` and a stream's `streams.<stream>.enabled`: they're named explicitly, and never in the app-wide settings.

### Rejected
- **A name space per kind**: `stop backup` couldn't tell a hook from a routine
- **Hooks' settings under `routines.`**: they'd read as routines' everywhere settings are listed

Since replaced by "one runnable, one store, one folder and one verb set": a routine on events is a routine, so its settings are `routines.<name>.<field>`, its files `routines/<name>/`, and nothing is called a hook.

## Decision: Claude can fire hooks, but not add or trust a hook or a stream
Through the MCP server Claude can list and show hooks and streams, fire hooks (dry runs first), pause and stop them, as for programs. Adding, changing or trusting one stays mine: a hook acts unattended on outside data, and a stream is code the daemon runs. Their `--from` takes a path and isn't a tool argument; `automations fire`'s event comes as JSON on stdin, never a path to read.

### Rejected
- **Letting Claude add hooks, untrusted**: an action and a trigger Claude chose would be one trust away from acting on every email

Since replaced, for the command, by "one runnable, one store, one folder and one verb set": a sample event goes to `run` (`event_json` over MCP), and `automations create` refuses a routine on events. And, for trusting and adding a stream, by "Claude gets the commands I use most as tools, and the CLI in its shell for the rest": Claude does them only when I ask.

## Decision: programs get the desktop session's display
A hook's action is often opening something: a meeting's link, an app. On macOS a LaunchAgent opens apps in my session as is; on Linux a program needs the display and the session bus. Every program is given the display variables the daemon has (`DISPLAY`, `WAYLAND_DISPLAY`, `XAUTHORITY`, `XDG_RUNTIME_DIR`, `DBUS_SESSION_BUS_ADDRESS`, the session's type and desktop), and nothing else from its environment: they say where the desktop is, not what the app knows. Under systemd they're the user manager's, there when the desktop session imports them.

### Rejected
- **Only for hooks**: a scheduled program can open a report too, and two environments would be two things to document
- **Passing the whole environment**: the app's own keys and whatever launchd or systemd happened to set

## Decision: what runs code declares its permissions; a prompt needs its plugins'
A key-press hook looked healthy until it fired: then its stream failed for lack of Input Monitoring, and its action's `notify_me` failed because notifications were off for the app. What the OS must allow is known by whoever wrote the code that needs it, so that's where it's declared: a plugin (`plugin.yaml` or the config entry), a program, a program hook and a stream. A prompt runs no code of its own: it needs the permissions of the plugins in its `autonomator.servers` (and notifications when it lists the app's `notify_me`), and a hook needs its action's and its stream's. The set is macOS's privacy permissions, closed, so a typo is refused rather than ignored.

### Rejected
- **Discovering them at the first run**: the failure that started this; health stays green until something fails, on a hook maybe days later, and the failure names a tool, not the permission
- **Routines declaring their own**: a routine doesn't know what its plugins do with the OS, every routine using a plugin would repeat the plugin's list, and one forgetting it would look healthy; the plugin's author knows
- **An open list of names**: a misspelled permission would be silently never checked

## Decision: the daemon checks permissions and records them; everything else reads the record
macOS answers a permission check for the process responsible for the one checking: a command typed in a terminal gets the terminal's answer (on this Mac, `IOHIDCheckAccess` and `AXIsProcessTrusted` from Ghostty's shell say granted, with TCC's log naming `com.mitchellh.ghostty` as responsible), while the same binary launched by launchd gets its own (not granted, TCC naming the binary itself), and a child it starts is attributed to it. The daemon is launched by launchd from the app's bundle and signed as the app, and it starts the streams and the plugins' servers, so its answer is the one that matters. It checks every permission on each pass, not only those something declares now, so a review of something just added already has an answer, and writes them to `permissions.json`; the CLI, readiness, run status and the MCP server read it. With nothing recorded the state is "not checked", shown but never a problem: the daemon checks at the start of every pass, before it schedules anything or starts a stream, so it never acts on one unchecked, and a CLI refreshing run status before that first check (right after an install) would otherwise turn health red for nothing. A permission that can't be checked is "unknown" and never a problem: a guess would be a false red. Each pass checks in a fresh child process of the daemon: macOS caches its answers in a process that keeps running, so the daemon asking itself kept saying granted after I took Input Monitoring away, while the stream it started was refused; a child is attributed to the app exactly as a stream or a plugin's server is, and starts with nothing cached.

### Rejected
- **Checking from the CLI**: from a terminal it would answer for the terminal, saying granted when the app isn't, the false green this exists to remove; from the menu bar app it would be right only by luck of who ran it
- **Only what's enabled**: a review of something off would say "not checked" for the permission it's about to need
- **Guessing Full Disk Access** (reading a protected file) **or Automation** (asking about some app): a heuristic that's wrong both ways; "unknown" says what's true
- **"Not checked" as a problem**: right after an install, before the daemon's first pass, the CLI refreshing run status turned health red until the next pass
- **The daemon checking in its own process**: macOS answers it once and caches that, so a permission taken away after it started still read granted

Since "a permission is checked by a hook and asked for over the socket", what the daemon finds is on each permission's object in its memory, not in `permissions.json`, and it's found every minute and as the daemon starts, not on each pass.

## Decision: asking for a permission goes through the daemon
macOS shows its prompt, naming the app, only to a process attributed to the app, and only once; after that a permission is changed in System Settings. `permissions request` leaves a request file the daemon takes within half a second; it asks macOS, records whether it could and what macOS says once answered, and the command prints that with the page's address, so a frontend's Grant… is that command, then opening the address when it's still missing and macOS didn't ask: the command returns within seconds, before I've answered the prompt, and the settings page opened over the prompt hid it and the app's window behind both.

### Rejected
- **The command asking itself**: right when the menu bar app runs it (it shares the app's identity), wrong from a terminal or an MCP client, where the prompt would name the terminal and the grant go to it
- **Only opening System Settings**: Calendars, Contacts, Camera and Microphone list only apps that have asked, so there'd be nothing to turn on

Since "a permission is checked by a hook and asked for over the socket", the request is a request to the daemon, and the request file went.

## Decision: the app declares every permission a plugin might ask for, up front
Calendars, reminders, contacts, the camera, the microphone and Apple Events can only be asked for by an app whose `Info.plist` says why, and, under the hardened runtime, whose signature carries the matching entitlement; otherwise macOS ends the process that asks. The engine doesn't know which a build's plugins will need, so every app built on it declares them all, with one plain reason: something I turn on may need it. Declaring one asks for nothing: macOS prompts only when the daemon asks, which only Grant… (`permissions request`) does, once per permission.

### Rejected
- **Declaring per build, from its plugins' permissions**: the plist and signature are made by the engine's scripts, and a plugin added later through the config would need a rebuild to be granted anything
- **Declaring none**: those permissions couldn't be granted to the app at all

## Decision: pluginapi gets one field for permissions, `Plugin.Permissions`
Since replaced: permissions are among `Plugin.Dependencies` (see "a plugin declares one list of dependencies").

A compiled-in plugin declares its permissions in `Plugin.Permissions`, a list of names, meaningful for both kinds: what an in-process plugin's Go code needs, or what a preset external server needs. A config entry replacing a preset declares its own (`mcpServers.<name>.permissions`, in `config.Server`, the engine's), since it may be another server. Names are checked by `App.Validate`, so a typo stops the app at start.

### Rejected
- **A field on `ServerSpec`**: the config file's server entries would have it for free, but in-process plugins have no spec, so it would take a second field, and `ServerSpec` would carry something that isn't how to reach a server
- **Typed constants in pluginapi**: more public surface to keep stable for eleven strings the engine checks anyway

## Decision: trust covers permissions; what was trusted before them covers what it needs
Since replaced by "a dependency is the thing itself, and the lists form a graph": trust records no permissions, and a permission is granted or not.

A routine's, a program's, a hook's or a stream's approval includes the permissions it needs, so one a plugin or a file adds later is a change to review, said in words. Records written before permissions existed have none; they cover whatever is needed now, and `InitTrust` (run by edits, real runs and the daemon) records that once, as trusting at first use did for routines older than trust. Every new record writes its list, empty included, so the two can't be confused.

### Rejected
- **Every routine untrusted after the update**: notify now declaring notifications would have untrusted every routine using it, asking me again about what I'd already approved and stopping them all until I did
- **Ignoring permissions in trust**: a plugin could start needing Screen Recording and every routine using it would keep running without my seeing it

## Decision: a permission change starts health afresh, recorded as a reset time, not by changing runs
After I took Input Monitoring away and gave it back, the key stream restarted fine, but both hooks on it stayed red with its old error until a key event came, which might be never. What a run or a stream's last attempt says was found under the permissions it had then; once they change, it no longer says how things go now. So the daemon records, with each check, what each routine, program, hook and stream needs and each one's status (`needs` in `permissions.json`); one whose entry changed (allowed, taken away, or another set of permissions declared) gets a `healthResetAt` in run status, and a stream's last error is cleared. Health then skips a last run that started before it: neither red nor green, until it runs again. A hook needs its stream's permissions too, so a change to the stream's resets the hooks on it. A permission still missing is readiness, not a past run, so a revoke still turns it red, with only that. The reset is judged against when the run started, not when it finished: a run that started before the change ran with the old permissions, however long it took.

### Rejected
- **Deleting or rewriting the runs**: history is what happened, and `runs` and the run's report would lose the failure I may want to read
- **Clearing a stream's error on a timer** (a live stream still running a minute after it starts): I turned it down; a stream's error clears as it always has, once it works again (a poll that works, a live stream printing an event), and now also when a permission it needs changes
- **Detecting the change from the state alone** (granted before, missing now): a program or plugin declaring another permission changes what it needs too, and comparing each thing's own needs covers both
- **Resetting everything on any change**: a routine that doesn't need the permission keeps a failure that's still true
- **Green after a reset**: a success from before the change says no more than a failure does

Since replaced, for the record, by "a dependency is what's depended on; a run meets its dependencies first": what each thing needs is recorded as its unmet dependencies, by name, in `unmet.json`. Since replaced altogether by "a dependency lost mid-run keeps the failure; nothing starts health afresh": see the requirement "a dependency lost mid-run keeps the failure".

## Decision: a stream's problem is one reason, naming the hooks on it
A stream shared by several hooks put its error in the red dot's reasons once per hook: two hooks on the key stream listed the same "can't listen to the keyboard" twice, which read as two problems, or as the app's own fault. A stream's problem (failing, untrusted, paused, a permission only it needs) is one problem however many hooks share it, so run status keeps it apart on each hook (`streamProblem`, said about the stream) and makes one reason of it, naming the hooks that listen, with the stream's name so choosing it opens the stream's window, where it's fixed. Health is red once for it. Each hook's own `problem`, its window and `automations show` still say it's waiting on its stream and why; the hook's own reason says only what else is wrong with it. A missing stream, or one that doesn't load, stays each hook's: there's no stream window to open.

### Rejected
- **Keeping one reason per hook**: the same problem repeated, and each opened a hook's window, one step from where it's fixed
- **Dropping the stream's problem from the hooks**: a hook's window would look fine while it hears nothing
- **Frontends grouping reasons themselves**: that's a decision about health, which is the core's

Since replaced, for its shape, by "one description per thing": `streamProblem` is gone; a routine's `problems` are values, and one about its stream says so (`stream`).

## Decision: a change wakes the daemon through a file it looks for every 250 ms
Turning a hook on started its stream only on the daemon's next pass, up to 30 seconds later: key presses in between were lost, and it looked broken. Every change to what the daemon runs reaches it within about a second instead. A command that changes something writes a `wake` file from the CLI's one post-command hook (`App.Changed`, with run status brought up to date), so no command can forget it and read-only ones (`trust --check`, polled by an open review) never wake it; the daemon looks for the file every 250 ms, as it looks for permission requests, removes it and makes a pass then, the same pass as every 30 seconds. Removing it before the pass gives a change made during the pass a pass of its own. A permission is changed outside the app, so after a request the daemon follows that permission for a few minutes, checking it every 2 seconds in a fresh child process, and makes a pass once it changes.

### Rejected
- **A shorter pass**: every pass loads everything and checks permissions in a child process; once a second all day costs more than a missing file checked four times a second
- **File-system notifications** (FSEvents, inotify): a dependency and an OS-specific path for what one failed remove does on any OS
- **A socket or a signal to the daemon**: something to listen on, find and clean up, and a signal means knowing its process, which `login-items` owns
- **Each command waking it itself**: a command added later would forget, and the rule would live in many places
- **Checking every permission every few seconds**: a child process that often for a change that happens rarely; following one only after it's asked for covers Grant…

Since replaced by "commands ask the daemon over a local socket": a command that changed something asks the daemon for a pass, and the `wake` file went.

## Decision: a stream declares the events it prints, each with a label; a hook picks one
A stream is what knows what can happen, so it says so: `events` in its `stream.yaml` maps each type it prints to a label in words ("key.end: End key pressed"). A hook's `on.type` must be one of them, checked when it's added or updated, and a readiness problem when the stream later drops it; leaving the type out still means every event. Everything that says what a hook acts on uses the label, "When End key pressed (from nav-keys)", instead of a type only its author reads. The events are part of the stream's approval, so a review says which one was added, dropped or relabelled. A map, not a list of objects: one line per event, its order kept, and a type can't appear twice.

A printed event whose type isn't declared is dropped and logged once per type, and the stream isn't failing: its other events still reach their hooks, a poll's cursor still moves on, and no hook could listen for that type anyway. Failing the stream would make health red and, for a poll, refuse the cursor, so one stray type would stop every hook on it until the stream is fixed.

A stream written before `events` existed keeps working as it did, printing any type, with a hint in its window and `streams show` (`hint`) to declare them. A hint is never a problem or a reason: it works exactly as before, and red for a working stream would be a false alarm I'd learn to ignore.

### Rejected
- **One stream per trigger** (a key stream for Home, another for End): the same process runs twice, asks the OS for the same permissions twice and is trusted twice, for what one process sees anyway
- **Hooks naming types freely**: a typo listens forever for an event that never comes, and every window shows a code instead of what it means
- **Labels in the hook**: each hook would name the same event its own way; the stream is the one place that knows what it prints
- **Refusing to load a stream without `events`**: hooks I rely on would stop until I edit a file that works
- **Failing the stream on an undeclared type**: one stray event would turn it red and, for a poll, hold back every other event behind its cursor

## Decision: what only needs turning on is setup's, one reason
A routine, program or hook that isn't trusted (or whose stream isn't), never or not since it changed, is a turn-on step in setup whether it's on or off: one added off was never turned on, so it isn't paused on purpose, while one trusted and then paused is, and is no step. While it's on, run status gives it no reason of its own (`turnOn`): the menu says setup isn't finished, once, and setup turns each on in a row, review and confirm, without closing anything. Anything else wrong (a failed run, a failing stream, a missing permission) stays its own reason.

### Rejected
- **A reason per item, each opening its window**: three changed hooks were three lines, and turning each on meant opening the menu, the window, acting, closing, and again
- **Turning them all on with one confirm, unreviewed**: each changed executable is what trust exists to show

Since replaced, for run status, by "status is the tree's snapshot, written by one function": an untrusted automation that's on is a reason of its own, `error` and `setup`; it notifies nothing, as no setup step does, and `turnOn` left run status. Since "setup is the setup problems", one never started is a reason too, on or off, and one paused afterwards isn't.

## Decision: a reopen from a notification click is told by its sender
macOS delivers a click on one of the app's notifications twice: the notification response, then a reopen Apple event sent by `usernoted`, the same event Finder, Spotlight and Launchpad send. autonomator-ui answers a reopen with the window run status's `open` names, so it reads the reopen's sender (its PID, then its executable) and opens nothing for one from `usernoted`: the click alone decides what opens.

### Rejected
- **Ignoring a reopen near a click in time**: a guess about timing, which a slow machine or a quick second open breaks
- **No window on reopen**: opening the app from Finder or Spotlight while it runs should still show where it stands

## Decision: agent CLIs through a protocol, one implementation per version
The `claude-code` and `codex` backends depend on their CLI's flags, config keys and output, and a CLI that doesn't match them fails in the middle of a run, on a schedule, where nobody is watching. So everything a backend asks of its CLI is one interface per CLI (`claudecode.Protocol`, `codex.Protocol`), with an implementation per CLI version that changed something it relies on, picked at run time from `<cli> --version`. A new implementation embeds the previous one and overrides what changed, so it says only the difference. An app already installed is updated without having to update its CLI too: it keeps using the implementation for the version it has, and only a CLI older than every implementation kept is refused, with a clear message rather than a broken run. A new implementation is added only when a CLI release breaks one of these operations. Both CLIs share the version, its cache and the picking; only what each CLI does differs.

No installer checks a CLI's version: a new install's backend question is setup's backend step, which says when the chosen CLI is missing or older than every implementation, and an update keeps working on any version an implementation is for.

### Rejected
- **One minimum, raised with each change**: every app update that needed a newer CLI would require updating it first
- **Checking `--version` on every run**: it would start the CLI (Node, for Claude Code) on every run, so the version is cached until the binary changes, and for an hour at most
- **A note in the installer instead of a refusal**: notes in an installer's output get skipped, and the failure would only show up later as broken runs
- **A protocol for Claude Code only**: Codex's flags and config keys (its feature toggles especially) change between releases too, and a run broken by one would be found the same way, on a schedule

## Decision: one Backend interface, one package per backend
Each model backend is a package of its own (`llm/api`, `llm/claudecode`, `llm/codex`) implementing one `llm.Backend` interface: what it runs routines with, whether it's ready and the sign-in that fixes it, its models, built-in tools, usage limit, keys, and its agent CLI's MCP server. A backend without a capability answers with zero values: it embeds `llm.Unsupported`, so the none backend is three methods. What a backend says of itself on any machine (experimental, its settings, model providers, default model, built-in tools) is one `Info` value; its agent CLI's MCP servers are an `llm.MCPConfig` that names the CLI in words and says what connecting it does, so setup and `mcp connect` word every CLI the same way; its keys carry the former names `auth login` still takes (`Aliases`) and, for a CLI with its own sign-in, how to sign in there (`Elsewhere`). What they share (the run loop and tool gateway, the outcome contract, the run's record, running an agent CLI, finding one and its version) is `llm`; `llm/registry` maps `llm.backend`'s values to them. The engine and the CLI select one and use it only through the interface; nothing in `llm` knows the engine or the CLI. Adding a backend is a package and a registry entry, and what a backend does is in one place instead of spread over the engine, the CLI and the run loop.

Deliberate exceptions, where the engine or the CLI names a backend's package:
- Claude Code's status line is Claude Code's own, not a backend capability: setup's usage step and the `usage statusline` and `uninstall` commands call `claudecode` for it
- The api backend's settings: setup's backend step takes its question and commands from `api.SetupHints`, and the interactive `setup` asks for its URL and model through `api` (listing the server's models), since only it has settings to ask for

### Rejected
- **A struct of function fields per backend**: every capability was a field that could be nil, checked at each use, and each backend's code was split between the engine (finding it, readiness, keys) and the run loop
- **Optional interfaces per capability**: each use would need a type assertion, and a missing method would go unnoticed instead of failing to compile
- **A method per descriptive fact, or MCP problem and connect methods**: more methods every backend had to answer, most with the same zero
- **Whether the app picks a saved session's ID on the interface**: only agent CLIs keep sessions, so it stays on the runner they share

Since replaced, for former names, by "what an earlier version left is migrated once, in one place": `auth login` no longer takes them, and `Aliases` is gone; for usage, by "the core gives its words and targets": a backend gives its usage meter.

## Decision: the MCP client, plugins and sign-ins are packages of their own
Since replaced, for plugins, by "a plugin is a section of the config file; none is defined in code": connecting fills in a server's secrets and connects; no plugin needs an app, and none is served in the app's process.

`internal/mcp` is only the MCP client: transports, connecting (with its timeout), listing and calling tools, and OAuth sign-ins, their tokens kept through a `TokenStore` it's given. It gets a server's `ServerSpec` (its own type: how a server is reached) already resolved, secrets filled in, a pre-registered app's client credentials passed in, and `Auth` set to `oauth` for an OAuth sign-in (the default for a remote server is `config.OAuth`'s, applied by `plugins`, so the rule has one definition); it imports nothing of plugins, secrets or the engine. `internal/plugins` is the plugins and servers (`plugins.Set`): finding them, adding and removing servers and accounts (`Add`, `AddAccount`, `Remove`: names, clashes, replacing, writing the config, installed folders), trying, checking and installing them, and connecting, which fills in secrets, opens needed apps and builds an in-process server for the run through `Set.Serve`, the engine's (the `Host` it hands a plugin needs the engine's notifications and folders). `engine/internal/signin` is sign-ins (`signin.Set`): finding one, where it stands, forgetting it, and the login sequence behind a `signin.UI` the CLI's terminal and MCP prompts implement; the engine builds the list (`App.SignIns`), since it needs the backend registry and the backends' environment, and the app's folders where programs, hooks and streams are. `cli/internal/browser` opens a link or shows a file, for the CLI. `llm` runs an agent with an `llm.Connect` function, so it knows neither plugins nor runs. The engine and the CLI keep what's theirs: readiness, runs, the host, and flags, output and the two login UIs.

Deliberate choices:
- `ServerSpec` is `mcp`'s, and the config file's server entry (`config.Server`) embeds it, rather than a copy in each: a second type would be converted at every connect, field by field
- A trial's JSON is `plugins.Trial` and `plugins.Tool` themselves: the contract generator names `plugins` types `Plugin<Name>` (descriptions too), so the contracts keep `PluginTrial` and `PluginTool` without a copy in the CLI
- Copying a symlink on install is in `plugins` (`copylink`), with the install it's for
- Whether an app runs is its own running script's answer, so there's nothing for tests to replace: they give their apps scripts.
- Removing a server forgets its credentials through a function the engine passes (`App.Forget`): sign-ins are `signin`'s, which imports `plugins`

### Rejected
- **A `Connector` in `mcp` holding the servers and the secrets store**: the client then knew plugins, secrets references and runs, and every caller of `llm` built one
- **Sign-ins listed in `signin`**: it would need the backend registry and environment and the app's folders, which are the engine's
- **`OAuth` in both `config` and `mcp`**: two copies of one rule (a remote server signs in with OAuth unless it says otherwise)

Since replaced, for apps, by "a plugin declares one list of dependencies" (a plugin's apps are among its `Dependencies`; there's no `Set.Apps`), and, for tools, by "one description per thing" (one `mcp.Tool`; `plugins.Tool` and `PluginTool` are gone).

## Decision: template updates are told by content, versions are for reading
Whether a template changed since I installed from it is told by a hash of its content (a routine template's file; a folder template's files, its build's source folder included), recorded at install with a hash of what was written. A changed template hash is what's offered; a changed install hash is that I edited my copy. Versions are a template's own field, shown beside it, so I can tell where I am at a glance, but they decide nothing: a template edited without its version raised is still offered, and one whose version alone changed isn't. Ticking one in the window is the trust decision for what replaces it, so a trusted one stays trusted; an untrusted one stays as it was. What I leave unticked is passed over: `templates override --skip-rest` overrides the ticked ones and skips the rest in one command, so which ones are left (not blocked, not brought along with a ticked one) is worked out once, in the core.

### Rejected
- **Each frontend skipping what's left with a second command**: the rule for what's left written twice, and a second failure to explain after the first succeeded
- **Versions decide**: an edit made without raising the version would never reach anyone, and nothing can check a version was raised without a record of every previous release's content
- **Hashes only**: a hash says something changed but not where I am, and two installs can't be compared at a glance
- **Re-trusting each override by hand**: the window is already my review of each one, ticked one by one; asking again would only make an update turn things off
- **Overriding by itself, or ticked by default**: a routine is mine to edit once installed, and my edits would be lost without my say
- **Offering every install again on each update**: a change I passed over would be asked about after every release

## Decision: a release keeps the previous release's signer
macOS keeps a permission granted to the app (Calendars, Input Monitoring, …) across an update only while the app's designated requirement, its identifier and signing certificate, stays the same. A release signed with another certificate takes every grant away from everyone who updates, silently: streams that need one go red. So `make publish` compares the new macOS app's designated requirement with the previous release's and refuses a different one, unless `ALLOW_NEW_SIGNER=1` says the change is meant (moving to a Developer ID, say).

### Rejected
- **Remembering which identity to use**: the mistake it guards against is signing with the wrong one, so the check has to look at what was actually published
- **Comparing with the local install**: a dev build may be signed differently on purpose; the previous release is what updates come from

## Decision: a bug report is a filled-in GitHub issue the reporter submits
`report` opens the app's bug-report repository's new-issue page with the title and body in its address, and the reporter submits it from their own GitHub account. Nothing is hosted and the app holds no secret, and the report comes from someone who can be asked for more. A page's address can't carry a file (and holds about 8 KB, so the body loses its runs, then its description's end, to fit), so the logs are a zip shown in the file manager to drag onto the issue. The repository is the app's choice (`BugReports`), not its release repository: an app with private releases may want reports elsewhere, or none (empty: the commands say to send the exported logs). The zip is redacted as run records are, with the home folder written `~`, but keeps the runs' text: a reporter on a public repository has to read it, so the UI leaves **Attach logs** off until it's ticked, says so beside it, and says the issue is public on a public repository.

### Rejected
- **Filing it through the GitHub API with a token in the app**: anyone could take the token out of the binary
- **The reporter's `gh` sign-in**: only for people with `gh` installed and signed in, and the API can't attach files either, so the logs would be pasted into the issue's text (at most 64 KB)
- **A relay server filing issues for people without a GitHub account**: a server to host, a secret to keep and spam to handle, for reports that can't be followed up
- **An issue form with fields to fill in from the address**: it has to exist in the repository, and another app's repository wouldn't have it; a plain body works on any repository

## Decision: the app keeps open the apps plugins need, rather than checking they open at login
Since replaced, for plugins, by "a plugin is a section of the config file; none is defined in code": a plugin needs no app; programs and streams still name the apps they need.

A plugin bridging to a desktop app (iMCP) does nothing while the app is quit: its server waits for it, and a run waited until its connect gave up. Whether the app opens at login can't be read reliably on macOS: an app that adds itself as a login item is recorded where only an administrator's tool reads it, and System Events' list misses those and needs an Automation permission. The daemon starts at login already, so it opens the app itself (in the background) while a routine or hook that's on uses the plugin, and connecting opens it first; setup's step says whether it runs, which is what matters. Opening one isn't counted as a change: read-only commands that connect (`automations check`, `doctor`) open it too.

### Rejected
- **A setup step checking the app opens at login**: it can't be told reliably, so it would say no when it's yes
- **Opening it only before a run**: setup and health would show nothing wrong until a run, and a hook's run waits on it
- **Failing the connect without opening it**: the fix is opening it, which the app can do

## Decision: a plugin can need several apps, some only for some of its tools
Since replaced: apps became an installation kind that a plugin names among its `Plugin.Dependencies` (`pluginapi.App(name)`, `.ForTools(…)`; see "a dependency is the thing itself, and the lists form a graph" and "a plugin declares one list of dependencies").

A plugin may bridge to more than one app, and one of them may serve only a few of its tools (Apple Mail for a plugin's mail tools, say): requiring it for every routine that uses the plugin would keep an app open, and a setup step red, for routines that never touch it. So `pluginapi` gained `Plugin.Apps` (further apps beside `App`, which stays as it was so plugins written against it don't change) and `App.Tools` (the tools that need it): an app with tools is needed only by routines and hooks that allow one of them, and connecting doesn't open it, since the plugin answers without it. `plugins open-app` takes an app's name as well as a plugin's, so each app's setup step opens that app.

### Rejected
- **A plugin per app**: the tools are one server's; splitting it would split its sign-in and configuration
- **Replacing `App` with a list**: every plugin already written against `App` would break
- **Opening every app on connect**: a routine with no tool that needs the app would wait on it, and fail when it isn't installed

## Decision: Windows, experimental: unsigned, amd64 only, tested in a VM on my Mac
The Windows version is the Linux one's parts built for Windows, offered as experimental. Releases are unsigned, as Linux's are: what's installed is checked against `SHA256SUMS`, and installing through `install.ps1` (which downloads the zip itself) keeps SmartScreen out of the way, since it checks only what a browser marked as downloaded. Smart App Control, where it's on, blocks unsigned programs and can't be got round; Getting started says so. Only amd64 is built: Windows on Arm runs it under emulation. It's tried in a Windows 11 arm64 VM on my Mac (QEMU, headless, driven over SSH, its screen read over VNC) and on GitHub's `windows-latest` runner.

### Rejected
- **Signing with Azure Artifact Signing** (about $10 a month): reported to have paused onboarding individual developers (Microsoft Q&A, March 2026); signing is added once it takes individuals again
- **An OV certificate**: it lives on a hardware token no GitHub runner can hold
- **An arm64 build too**: the windows app's cgo build for arm64 needs a second toolchain (llvm-mingw) or runner, for what emulation already runs
- **A borrowed PC for testing**: not always there, not scriptable over SSH, can't be reset; what the VM can't show (a real GPU's OpenGL, a native amd64 CPU) the runner and the first people trying it do

## Decision: on Windows, what starts detached gets a console that's never shown
The daemon, an update and `start`'s runs start with `CREATE_NO_WINDOW` (with `CREATE_NEW_PROCESS_GROUP`, and out of the starter's job where it allows): a console of their own, never shown, which the console programs they start (a routine's program, `claude`, the installer's commands) share.

### Rejected
- **`DETACHED_PROCESS`**: no console at all, so each console program it starts opens a window of its own, and `CTRL_BREAK_EVENT` can't reach them

Since replaced, for the command, by "one runnable, one store, one folder and one verb set": `start` is `run --detach`.

## Decision: the process is the daemon, in words and in the names the OS keeps

The long-running process was "the scheduler" in some places and "the daemon" in others, while scheduling is only one of the things it does: it runs the streams, the hooks on them, the gatherers and the remotes' sessions, and answers every command over its socket. It is the daemon everywhere now: in what's shown, in the code and in what the OS stores, so its login items are `<prefix>.autono.daemon`, `autono-daemon.service` and the `autono-daemon` Run value, and it logs to `daemon.log`. "Scheduler" keeps its narrow sense, the clock and the dispatcher working out what's due (`scheduler-state.json` is theirs). The core is the whole of the Go code, everything but the frontends and the relay; the daemon is one process of it, the long-lived one that owns state, gathers, judges and answers, and commands are its other processes, which ask the daemon and exit. An app installed under the old names would keep its old login item beside the new one, which would start a second daemon, so the installer removes the old one on update and uninstall (`RETIRED_DAEMON_LABEL` in `install.env`), carrying over whether it starts at login.

### Rejected
- **Keeping the stored names**: a `scheduler.log` holding the daemon's log, and labels that disagree with every word the app shows, for every install from now on, to spare one update
- **The daemon removing its old login item when it starts**: the old one would already have started a daemon of its own, and login items are the installer's and `login-items`' to write, not the core's
- **"The core" as the process's name**: the core is all the Go code, not one process in it

## Decision: the Windows daemon starts at login through a launcher of its own, `autonomator-start`
`autono.exe` is a console program: started from the Run key it gets a console window of its own, and, its parent being Explorer, cobra takes it for a double-click and only says to run it from a terminal. The Run value runs `autonomator-start.exe <command>.exe login-items start`: a tiny GUI program that opens no window and runs the command with a console that's never shown, which starts the daemon detached.

### Rejected
- **The tray starting the daemon**: turning the tray off at login would turn the daemon off too
- **The CLI built as a GUI program**: its output would be lost in terminals
- **`conhost --headless`**: undocumented
- **A Task Scheduler task**: a console program it starts at logon shows a window too, and running it without one needs my password stored or S4U, which can't reach my credentials

## Decision: the Windows daemon is stopped by a named event, else by its PID
`login-items stop` sets `Local\<bundle ID>.Daemon.Stop.<hash>`, which the daemon waits on, so its runs end and record how they ended; one still running 15 seconds later is ended by the PID it wrote, with its runs. The daemon holds that event open while it runs, so whether it exists is whether a daemon runs: asking never touches the daemon lock. Starts take a lock of their own, so the two Run values starting it at login start one. Starting at login is turned on and off in `StartupApproved\Run`, where Windows itself (Task Manager, Settings) does it.

### Rejected
- **A signal**: Windows has none another process can send
- **`CTRL_BREAK_EVENT`**: it needs a console in common, which the detached daemon shares with nothing
- **Terminating it at once**: its runs would be cut off unrecorded
- **Deleting the Run value to turn it off**: it would lose what it runs, which only the installer knows
- **Asking whether it runs by trying the daemon lock**: the daemon takes it once, without waiting, so a check holding it at that moment made the daemon exit as if another ran

## Decision: on Windows, a run's process tree stands in for its process group
A program or an agent CLI runs in a process group of its own, asked to end with `CTRL_BREAK_EVENT`; killing it ends it and every process descended from it that started since it did, found by parent ID in a process snapshot.

### Rejected
- **A Job object (kill on close)**: `os/exec` can't start a process inside one (that needs it started suspended, put in the job, then resumed), and putting it in one after it starts misses what it starts at once

## Decision: Windows' status line command is written for Git Bash and PowerShell alike
Claude Code on Windows runs status line commands through Git Bash when it's installed, else PowerShell, whose quoting has no form in common: an unquoted path with forward slashes reads the same in both, and a short (8.3) name has no spaces. The status line I had before is run the same way.

### Rejected
- **PowerShell's `& '<path>'`**: Git Bash, where most Claude Code users on Windows have it, can't read it
- **`cmd /c`**: neither shell runs it that way, so a status line written for them would break

## Decision: Credential Manager values are kept in parts when long
A credential holds at most 2,560 bytes, less than some OAuth tokens with their refresh tokens; a longer value is split across `<target>#1`, `#2`, …, the key's own credential saying how many. The Keychain and the Secret Service have no such limit, so only the Windows store splits.

### Rejected
- **Compressing it**: still unbounded
- **A file beside the config, encrypted with DPAPI**: a second store to keep, where the OS's own is the rule

## Decision: symlinks in a plugin's folder are copied as what they point to on Windows
Making a symlink needs Developer Mode or an administrator there.

### Rejected
- **A directory junction**: it needs no rights, but holds an absolute path, which moving the staged copy into place would break; and junctions are only for folders

## Decision: the Windows core is cross-compiled; only the windows app is built on Windows
None of the core, `autonomator-start` and the tray needs cgo, so `make package-windows` builds them anywhere `make` and `zip` are; the windows app (cgo) is built on `windows-latest` with its MinGW-w64 in the release workflow, and locally in the Linux windows app's Docker image, which carries MinGW-w64 too. Only the install test needs Windows.

### Rejected
- **The whole package on a Windows runner**: `make`, `zip` and bash aren't its tools, for steps Linux does as well
- **The windows app in Docker for releases too**: minutes cold on a runner, where MinGW-w64 is already installed

## Decision: an unknown subcommand is an error
Cobra checks a command's words only at the root: a group (`routines`, `hooks`) given a word that's none of its subcommands showed its help and exited 0, so a typo in a script passed. A group that can't run, with words left over, now skips its help and fails with cobra's own words for one: "unknown command", exit 1.

### Rejected
- **Making groups runnable to refuse the word**: each would become an MCP tool, and its usage line would change

## Decision: the core is vetted for Windows, not only built
A cross-compile builds no test files, so a test that used a unix-only file's helpers broke `go vet` and `go test` for Windows unnoticed. `GOOS=windows go vet ./...` type-checks the tests as well as the code, at about a build's cost, so it replaces the Windows build of the core in `make ci` and CI.

### Rejected
- **Both a build and vet**: vet already type-checks everything the build compiles

## Decision: Windows' installer replaces `bin\` file by file
Windows won't rename or delete a running `.exe`, nor the folder holding it, but will rename the `.exe`; during an update the CLI running it is running. `share\` is swapped whole; each file in `bin\` is renamed aside (`.old-<n>`) and removed by the next install.

### Rejected
- **Swapping the folder, as on macOS and Linux**: refused while anything in it runs
- **Scheduling the old files' removal at reboot**: needs an administrator

## Decision: the Windows tray's toasts go through PowerShell, their buttons through a URL scheme
Toasts are shown through Windows' WinRT API by a short PowerShell run with no window; a click and a button open the app's own URL scheme, registered to `autonomator-tray --activate`, which hands them to the running tray as `--open` is. The AppUserModelID's name and icon are registered under `HKCU\Software\Classes\AppUserModelId\<ID>`.

### Rejected
- **A COM activator for the buttons**: a COM server the tray would register and implement in WinRT's vtables, with no cgo
- **WinRT bindings in the tray**: a dependency or a vtable layer of its own, for toasts that are rare, where a second of PowerShell with no window is fine
- **Balloon notifications** (`Shell_NotifyIcon`): no buttons, so no Acknowledge
- **The AppUserModelID set on the Start menu shortcut**: that needs `IPropertyStore`, which PowerShell can't reach without compiling code

## Decision: one Windows tray through a file lock and a Unix socket
A lock on `tray.lock` makes one tray; `--open`, `--activate` and taking over reach it through `tray.sock`, as the windows app's window is held.

### Rejected
- **A named mutex**: it belongs to the thread that took it, which Go doesn't keep
- **A named pipe**: a pipe server of the tray's own, where Go's `net` speaks Unix sockets on Windows 10 1803 and later

## Decision: renamed to Autonomator, with no move of earlier installs
The app automates processes that run on their own: it needs little of me, and has no chat window of its own; I take part through what it drafts and queues for my approval. Its first name said only half of that, so it's Autonomator (`autono`, `autonomator`), everywhere, identifiers included. An install made under the earlier name isn't moved: it's reinstalled by hand. The few installs there were didn't justify keeping migration code in the installers, the core and every release.

### Rejected
- **Renaming only what's shown**: the folder, bundle ID and CLI would keep the old name forever, in every path, log and command I type
- **Moving every earlier install with it** (its data, secrets, login items and MCP servers, by the installer and an `autono migrate`, with each release carrying its artifacts under the earlier name too): a lot of code, tests and release steps for a handful of installs, and the name would live on in them

## Decision: updates follow a renamed repository's redirect
GitHub redirects a renamed repository's pages to the new name's (301), and its latest-release page then to the tag (302). Reading only the first redirect took the rename for "no releases": so `update`, `install.sh` and `install.ps1` follow a redirect to another repository's latest-release page on the same site (five at most), and `update` reads the release's files from the new name.

### Rejected
- **Following every redirect**: the tag is read from the redirect to it; following that one too would land on the release's page, which says nothing reliable about the tag

## Decision: cores reach each other over SSH, by running the CLI there
A remote is the `autono` CLI run over `ssh`. The CLI is already the API every frontend uses, with JSON contracts, so a remote is one more caller: no new API, no accounts, no certificates and no new port. SSH brings authentication (my keys), encryption and the network I already have, and a key can be limited to one command in `authorized_keys`.

### Rejected
- **An HTTPS API on each core**: a second API to keep in step with the CLI, tokens and certificates to manage, and a new open port on a machine that runs programs and models
- **A message broker or a hosted service in between**: something else to run and trust, for what one SSH connection does

## Decision: the daemon's long-lived sessions watch; each action opens a short session of its own
A long-lived session per remote gives the status, rows and notifications as the remote publishes them, without polling, and lists read what the daemon holds of it, so they cost no SSH. An action (run, stop, acknowledge) is rare and worth a handshake: opening a short `serve` session of its own, with the same client and the same version check, needs no channel between the CLI and the daemon (they share only files today), and works while the daemon is stopped.

### Rejected
- **`ssh host autono … --json` per call, for everything**: a handshake for every list, and polling for status and notifications
- **Actions through the daemon's session, over a local socket**: a socket (and a named pipe on Windows) between the CLI and the daemon to build and secure, to save under a second per action
- **The core's MCP server over SSH**: built for a model's tools, with no events for status or notifications, and limiting what another core may do would be harder there

The daemon has a local socket since "commands ask the daemon over a local socket", for status and changes; an action on a remote still opens a short session of its own.

## Decision: run history stays on the core that ran it, and comes a page at a time
A core's run history can be large (every run, with its tool calls), and it's rarely looked at beyond the latest runs. Keeping it where it ran, and fetching a page when I look, means nothing to keep in step and nothing growing on my desktop; paging by the last run's ID stays correct while new runs arrive.

### Rejected
- **A cache of remotes' history on the desktop**: storage and syncing for what's read rarely; can come later if paging proves slow
- **Paging by offset**: a run added between pages shifts every page by one

## Decision: the menu lists remotes' rows with mine, named with their remote
The menu's Automations › lists every row, mine and the remotes', in one list, each of a remote's as `<remote>:<name>`, with no heading per remote. The menu is for a glance and a click: the prefix says where a row is, as the CLI names it; a remote's state and when it was last seen are the window's, where each remote has its own section, headed by its worst problem as the core words it.

### Rejected
- **A section per remote, under its name**: as the window has them; in a menu it's noise for a fact a click away
- **Mine, then a separator, then the remotes'**: a remote is an extension of mine, and a running or failing row of a remote matters as much as one of mine
- **Rows by name alone**: two remotes' rows of the same name couldn't be told apart, nor a remote's from mine

## Decision: status lists what matters most first, and the menu shows its first 10
Run status gives its entries in the order of what matters most: those running, then those failing or needing attention, then the rest, each mine before a remote's, then by name. Automations › shows the first 10, then "And N more…", opening the window's list. A menu of dozens of rows outgrows the screen and stops being a glance, and what's happening and what's wrong are what I open the menu for. The order is the core's, so each frontend shows it as is and none ranks rows of its own.

### Rejected
- **Each frontend choosing its 10** (what it was: Swift's `MenuRow.list` and the tray's ranking alike): the same rule twice, outside the core
- **The first 10 by name**: a running or failing row past the tenth wouldn't show
- **The 10 kept in the list's order**, so rows don't jump about as runs start and end: the rule took a paragraph to say, and the dot moving with its row is what a glance follows

Since "`status` is the tree, and nothing else", the rows are `automations list`'s, and so is this order (`runstatus.ByWhatMatters`), wherever they're listed: the menu, the window (within each remote's section) and the CLI.

## Decision: the Linux tray's menu is widened by padding its version line
dbusmenu has no width: the desktop (GNOME's AppIndicator extension, KDE) sizes the menu to its widest row, which with short names leaves a narrow menu. The version line, the menu's first row and disabled, is padded with figure spaces to a fixed number of characters (`tray.MenuWidth`), so the menu is about 240 points wide. Figure spaces are neither trimmed nor collapsed by GTK, St or Qt labels. The Windows tray shares the menu, and is widened the same way.

### Rejected
- **A width property**: dbusmenu's item properties (label, icon, enabled, visible, toggle, shortcut, children-display) have none, and `fyne.io/systray` sets nothing else
- **Padding every row, or an empty row of its own**: more to pad, or a blank row in the menu, for the same result

## Decision: a remote can be another app on the same protocol
An app built on the engine differs only in its names, plugins and templates, and can't add commands, so any one speaking the same serve protocol answers every request the same way. Every action on a remote's row runs on the remote, with its own plugins and data; adding, trusting and installing on a remote are already refused here. At worst, something one app has and the other hasn't gets the remote's own error. The relay already accepts any app by protocol. `remotes.other-apps` (on by default) turns it off, for only this app's bundle ID; the remote's app name is shown when it isn't this one.

### Rejected
- **Only the same app, by default**: it kept Chrono Auto from showing a host running autono
- **An environment variable**: the daemon, started by the login item, never sees my shell's environment

## Decision: the system's `ssh`, not an SSH library
My SSH config (host aliases, `ProxyJump`, keys per host), my agent and my known hosts apply as they are, and I can test a destination with `ssh` myself. A library would need each of these done again.

### Rejected
- **`golang.org/x/crypto/ssh`**: no SSH config, agent forwarding or `ProxyJump` without work of its own, and a second known-hosts file to keep

## Decision: the desktop's core connects to remotes; frontends never do
A name's saved state is forgotten only when I delete it (`forgotten`, which drops its object and its entry). A file missing from one listing (an editor saving by rename, a folder moved and back) leaves its object, and its entry in `state.json`, as they were: it's out of the tree while it's gone, and comes back with its trust and runs. An object made later, for a name the daemon didn't hold at start, takes its saved state from the copy read at start. A load forgets only the objects that hold no saved state and that nothing installed reaches (a sign-in or a plugin nothing uses any more); a judgement forgets nothing, so a state change in the middle of one can't drop an object it's reading.

Since "a remote is reached only through its protocol, and nothing of it is kept" and "a remote's session is a stream the app ships, and a plain hook on it writes onto the remote's node", the daemon's sessions are its own streams (`follow <remote>`), and it keeps no copy of a remote's notifications. Frontends still never connect.

The daemon holds the sessions, rolls up health and records remote notifications, and the CLI gives frontends rows with a `remote` field. The macOS app, the tray and the windows app gain sections, not logic.

### Rejected
- **Each frontend connecting to remotes**: the same logic three times (Swift, the tray, Fyne), and three times as many SSH sessions
- **The CLI connecting on each command**: no session to watch status between commands, and a handshake per call

## Decision: an unreachable remote is red
A remote I can't reach is something that needs me, whether it's rebooting or down, and telling them apart isn't reliable. One rule (unreachable is `error`) keeps health simple; a reboot is red for a minute.

### Rejected
- **A grace period before red**: a down server hidden for that long, and one more setting
- **Unreachable as yellow, or a colour of its own**: yellow means something to acknowledge, and a fifth colour is one more thing to learn

## Decision: a remote is reached only through its protocol, and nothing of it is kept
A remote runs its own gatherers, keeps its own state and judges its own tree; the desktop reaches it only as a command reaches its own daemon, in three ways. What it publishes, followed through the daemon's session: its status (its verdict, the problems its walk found and its automations), its rows (its `automations list` and `streams list`, sent with the status they go with) and its notifications (all of them on connecting, then each as it's made or changes). Questions, asked when a screen needs them (`runs`, `runs show`, `show`), answered with its own view and not kept. State changes (run, stop, pause, acknowledge), which it applies. The daemon holds the latest publication in memory, on the remote's node, and the desktop's status and lists show it with its own: a remote is an extension of the local core, and reporting its statuses is the remote's job. The desktop keeps only what it alone knows: which of the remote's notifications it has shown as an OS notification (a replayed one counts as shown, so only what happens while connected pops up). Whether a remote's daemon runs is one of its problems, in its status like any other.

### Rejected
- **A copy of each remote kept on disk** (what it was: `remotes/<name>.json` with its status and rows, and its notifications in `state.json` with acknowledgements marked here): two places tracking one thing, revision counters for frontends to reread rows by, and a copy to keep in step; after a restart, a remote that can't be reached is red either way
- **Rows fetched by the desktop on each status change**: a question pretending to be a publication, asked by every follower (the relay too) instead of said once
- **A remote's automations only in the lists**: the menu read them apart, on a revision of its own, as a second source beside status
- **Serving every command a frontend might send** (what it was: `status`, `doctor`, the lists, `notifications list`, `trust`): the protocol offers only what a desktop or the relay sends, and grows when something needs more; what's published is never also asked
- **A remote's setup counted with mine**: its fixes can only be done on it, so here they're its problems, said as done there, and my setup is only mine
- **Whether its daemon runs, apart from its status** (the hello's `schedulerAlive`, a `scheduler` message): a problem like any other, already in the status it publishes

Since "a server publishes its tree, and its automations only in its rows", its status is its tree at `all`, and its automations reach the desktop only as its rows.

## Decision: acknowledging is a request to the core that owns the notification
Delivery is each follower's (every desktop pops a notification up once, by its own copy); acknowledging is the owner's, since it's about the thing I had to act on and every desktop must agree. So acknowledging one from a remote is `notifications ack` sent to that core, on a session of its own (not the stream's, which may be read-only), and the desktop shows it acknowledged when the stream's upsert says so, moments later. `ack --all` acknowledges what `list --waiting` shows, remotes' included, each sent to the core it came from, and **Acknowledge All** is that command: both frontends used to list the waiting ones and acknowledge each, the same rule written twice outside the core.

### Rejected
- **Marking the copy first and telling the remote after**: a desktop would show acknowledged what its core never heard of, and the others would disagree
- **Marking the desktop's copy once the remote answers** (what it was): a second record of what the remote already publishes
- **Acknowledging through the stream's session**: it may be read-only, and the stream is for what happened, not requests
- **`ack --all` staying this core's own, the frontends listing and acknowledging each**: "all" meaning something else in the terminal than on the screen, and the screen's rule copied into each frontend

## Decision: following a remote is read-only; what its key allows is said apart
The desktop's link to a remote only follows it (status, rows, notifications), like the relay, so it asks for `serve --read-only`. Whether I may act on that remote with this key is a fact about the key, not about the session: `hello.readOnlyKey`, which `serve` sets when sshd forced it to `serve --read-only`, and rows offer actions from it. Under a key forced to plain `serve`, a session that asks for `--read-only` gets one. Actions still open short full sessions of their own. `serve` knows a forced command by `SSH_ORIGINAL_COMMAND`, which sshd sets only under one; the forced command it supports is `<command> serve [--read-only]` itself. A wrapper forced in its place that runs whatever was asked makes a session asked for `--read-only` look like a read-only key, so rows offer no actions; acting still works through a full session.

### Rejected
- **The link dialing full `serve` and reading what the key allows from its session** (what it was): a following session able to act, and one fact (what the key allows) read off another (what the session asked)

## Decision: serve peers on different protocols are incompatible until they update
`hello.protocol` is the whole of what two serve peers (a desktop and its remote, the relay and its cores) agree on: one on another protocol is `incompatible`, and says which, until the older one updates. Every install updates itself, and only I use remotes, so a peer on another protocol is a state that lasts until its next update check, not something to work around. A change to what serve sends or answers bumps the protocol; nothing past `core/serve` knows older peers exist. A command added to what serve runs isn't such a change: no older client sends it, and an older core refuses it as it refuses any command it doesn't run ("serve doesn't run status"), which the client shows as it shows any refusal, so it needn't cut every peer off until both update (see "the relay asks a core for its graph as `status`, served read-only").

### Rejected
- **An adapter for older peers** (revisions within a protocol, an old server's window fetched and turned into the stream's messages, `readOnlyKey` worked out from `readOnly`): it caused most of the notification stream's bugs, in code that only ever ran in the hours between two updates, and every install updates itself
- **Each client handling both**: the engine and the relay each with a branch for old servers

## Decision: a core serves only its own routines, never its remotes'
Serving remotes' routines would let one core reach another's through a third, make loops possible (two desktops with each other as remotes) and blur whose problem a reason is. Each client connects to each core it wants.

### Rejected
- **Remotes passed through**: loops, doubled rows and health counted twice

## Decision: a server keeps secrets in a `0600` file
A server has no desktop keyring, and the Secret Service without a session needs a keyring daemon unlocked by a password no one types. A file only my user can read is what SSH keys and most server software rely on; encrypting it with a key kept on the same disk wouldn't protect it more.

### Rejected
- **The Secret Service with a headless keyring**: a daemon to start and unlock at boot, with the password stored somewhere anyway
- **An encrypted file with a key beside it**: no protection a `0600` file doesn't already give
- **systemd credentials**: only for system services, set up as root, and not something the CLI can write to

## Decision: on a server, sign-ins print the address and take back the redirect
OAuth expects a browser on the same machine. Printing the address and reading back the redirect that failed to load (or the code shown) needs nothing set up, works through any SSH session, and keeps PKCE and the state check.

### Rejected
- **Port forwarding the callback** (`ssh -L`): one more command to know, and a port to match per server
- **Signing in on the desktop and copying the tokens over**: refresh tokens used from two machines, which providers with rotating tokens revoke

## Decision: the app guards what's within its reach, and leaves the network to me
How my machines reach each other is mine: the app can't tell a tailnet from the open internet. What it controls it keeps closed by default: `serve` listens on nothing (SSH brings it its sessions), a host key SSH doesn't know is never accepted for me, `remotes add` prints the restricted `authorized_keys` line, and `doctor` checks the files holding a server's secrets are mine alone. Each is a default or advice, never a block on what I chose.

### Rejected
- **Accepting new host keys** (`StrictHostKeyChecking=accept-new`): convenient, and exactly how a connection to the wrong machine goes unnoticed
- **Requiring the restricted key**: a desktop that adds a remote is mine, with my own key; limiting it is worth offering, not enforcing
- **Setting up the network** (joining a tailnet, opening ports): decisions about my machines and accounts the app can't make for me

## Decision: servers on Linux only
A server is almost always Linux, and systemd is what keeps a core running there without a session. macOS and Windows servers would need their own services written and tested for little use.

### Rejected
- **macOS servers** (a launchd daemon without a session): the Keychain and permissions behave differently with no one logged in
- **Windows servers**: the Windows version is experimental

## Decision: a Windows core can't be a remote yet
Windows' OpenSSH server runs a session's command through `cmd`, whose quoting is its own, so the command line that runs `serve` (and a restricted key's forced command) would need a second form, tested on a Windows version that's still experimental. A client refuses a core whose `hello` says Windows, as incompatible, rather than fail in stranger ways later. A Windows desktop adding remotes needs none of this: its `ssh` is the client.

### Rejected
- **Quoting for `cmd` and PowerShell now**: a second command line to get right and test, for a platform still experimental

## Decision: the relay is an app of its own, sharing nothing with a core but the wire and its one client
The relay is the one part reachable from my phone, so it's the likeliest to be attacked, and a server may run it beside a core. Kept apart (its own binary, module and process, no core files or user), taken over it can reach a core only through what SSH and the core's forced command allow: `serve --read-only`. serve's protocol and its contracts are the whole interface, so the relay and the core change apart, tied only by the protocol number. The one code it takes from the core is serve's client, `core/serve` (standard library only, nothing of the engine), so the protocol is written once; its message types are generated from the core's contracts. A relay machine runs nothing that could run a model or a program.

### Rejected
- **The relay as a kind of core install** (`--relay`): the whole core on a machine that needs a web server, and the relay's process able to do what the core's code can
- **A second binary from the core's module**: the core's packages a build tag away, and the two drifting together instead of through a contract
- **Reading a core's files on the same machine**: a compromised relay with a core's state in reach, and two ways of reading a core instead of one
- **The relay connecting through a desktop**: a desktop that sleeps or roams would take every core with it

## Decision: the relay shows each core apart, offline instead of red
On my phone I want to see which machine is in what state. A desktop that's asleep is offline, not broken, and pooling every core into one status would hide which one needs me.

### Rejected
- **The desktop's rolled-up health on the relay**: one colour for everything, and an asleep laptop red all night

## Decision: the relay words only its own connection; a core's state is in the core's words
The relay had its own words for a core's state: whether its daemon ran (from the hello), a summary falling back to the first reason or to words for its health, and a hint picked by whether a reason was about notifications or gaps. A core's status already says each of these, as its own problems in its own words: a daemon that isn't running is a problem on its app, the summary is its worst problem, and each fix says what it needs. So the relay shows them as they come, and words only what's about its own session with the core: offline, incompatible, connecting, and last known while it's away.

### Rejected
- **The relay wording a core's daemon and summary itself**: a second text for what the core already publishes, which drifts from what my desktop says

## Decision: the relay has its own sign-in, one admin with a password, and no TLS of its own
Each layer protects itself: the network decides who can reach the relay, and the relay decides who can read it, so a mistake in one (a port left open, a tailnet shared with someone) doesn't hand over the other. A password with a session cookie is the least that does it and works in a PWA. Users are a list with roles from the start, holding one admin for now, so more users who each see some cores add rows, not a redesign. HTTPS stays with what's in front of the relay: everyone running one already has a way to reach their machines (a tailnet, a VPN, a reverse proxy) that brings certificates.

### Rejected
- **No sign-in, the network alone**: one layer, and one mistake in it exposes every core's runs
- **HTTP basic auth**: the password on every request, no signing out, and browsers' prompts handle a home-screen app badly
- **Passkeys**: the better sign-in, but more to build, and they need HTTPS and a stable origin before the first sign-in; they can come with more users
- **Signing in through another provider** (OAuth, the tailnet's identity): ties the relay to one provider or network
- **TLS in the relay** (certificates from files, or ACME): certificates to manage, when Tailscale, Caddy or nginx already do it

## Decision: the relay ships as a binary, and how it's confined is mine, with examples
Containers, systemd and plain users are each how someone already runs services; building one in (an image to publish, an installer that makes a system user) would choose for everyone and be one more thing to secure and release. The binary needs no root and writes only its state folder, so any of them can confine it; the examples (a non-root container with a read-only root, a systemd unit with a dynamic user and sandboxing) show the confinement I'd want. What it may ask of a core is decided on the core, by the forced command on its key, which the relay can't change; the relay checks the session is read-only before using it, so a key left unrestricted is caught at `remotes add`, not after a compromise.

### Rejected
- **A container image as the way to install it**: an image to build, publish and patch, for what a Dockerfile example lets me build myself
- **An installer that also makes a system user and a hardened unit**: root to install, and one way of running it chosen for everyone (the install script only puts the binary in place)
- **Read-only decided by the relay** (`serve --read-only` only because the relay asks): a compromised relay would ask for more
- **A restricted key as advice only**: a relay with an unrestricted key would work, and nothing would say so until it mattered

## Decision: the relay guards what's within its reach
What the relay controls it keeps closed by default: it listens only on this machine until I give it another address, and warns when I do, since without HTTPS in front the password crosses the network readable; its connections can only read. The warning is advice; the read-only key is the one block, since the relay's whole safety rests on it (see above).

### Rejected
- **Refusing a relay address beyond this machine**: the app can't know what's in front of it; a warning says what's at stake
- **Getting certificates for it**: what's in front of it (Tailscale, Caddy, nginx) already does

## Decision: the relay updates itself into its state, and starts the update only once it's checked again
Releases come often, and a relay left on an old version drifts from its cores' protocol, so it installs them itself unless I turn it off (`auto-update`, on by default). How it runs is mine, and the examples' confinement leaves it one writable place: a container's root and a systemd unit's `ProtectSystem=strict` keep its program read-only, and only its state is its own. So an update is staged in the state folder and handed off to with `exec` at the relay's start, one path for every way of running it: a plain install doesn't replace its own executable (it could), a container keeps its image as built, and no supervisor is needed, since the relay `exec`s the update itself. Only a release whose archive is in its `SHA256SUMS` is staged, as `install.sh` checks it. The hand-off downloads `SHA256SUMS` again rather than trusting what it kept: a taken-over relay can write its own state, so a binary or hash kept there proves nothing, and checking against the release at each start means only a released relay persists across a restart. It hands off only to the release GitHub calls the latest at that moment, the highest version staged, so a genuine older release planted in the state, or one retracted since, never runs. The bytes it runs are the ones it checked: it reads the archive once, extracts from what it hashed, hashes the binary it wrote again through the file it then `exec`s (on Linux, by its descriptor), and opens nothing through a link. An update that dies within its first minute isn't started again, so a bad release can't crash-loop a relay under a supervisor; it stays on what it was installed with until a newer release. The cost: a relay that starts without reaching GitHub runs its built-in version, trying again after a minute and backing off to an hour, until it reaches it; and a release under attack on GitHub itself is trusted as `install.sh` trusts it. It switches between pushes, waiting for the one in flight, so nothing is sent twice or cut short; what's still to push is in its outbox on disk.

### Rejected
- **Replacing its own executable**: works only where its program is writable, which the examples' confinement rules out, so two paths for one job
- **Exiting for the supervisor to restart it into the update**: needs a supervisor, and a relay run as myself would just stop
- **Trusting a hash kept in the state at staging**: the state is exactly what a taken-over relay can change
- **Handing off to whatever is staged and newer**: a genuine but older or retracted release, planted back, would run
- **Retrying only at the next daily check**: a relay started offline would run its old version for a day
- **Signing the relay's releases**: a key to keep and rotate; `SHA256SUMS` over https from the release is what `install.sh` trusts already
- **Never updating itself, only saying an update is available**: an update in a container meant copying a binary and rebuilding an image by hand, so relays stayed old

## Decision: every core streams all its notifications; extremities filter
`serve` sends every one of a core's notifications, on every session, read-only or not: each whole, all of them on connecting (one `replay` message), then each new or changed one. One stream, the same for everyone, is the simplest thing a core can offer, and what to do with it is the follower's: a desktop shows them all and pops up only what came live, the relay pushes only `system` ones. A filter in the core was a rule about each client in the one place that knows none of them: the relay's wish (no routine's words on the most exposed machine) shaped what every read-only session got, and setup's were dropped for everyone. The relay keeps its rule, in its own code, where it can later be per subscriber. Acknowledging stays out of reach of a read-only session.

### Rejected
- **Only `system` notifications in a read-only session** (what it was): a policy for one client inside the core, and a stream that differed by session
- **A filter asked for in serve's arguments**: the core would still own every client's rules, and an older relay would ask for what a newer core no longer filters
- **A bare signal, the follower fetching a window**: a round trip per change, and a window that can't hold what came during an outage

## Decision: the replay is one message
On connecting, `serve` sends every notification it holds in memory in one `replay` message right after `hello` (or, while its daemon isn't answering, as soon as it does), then each new or changed one as a `notification`. A notification kept before the session started is never sent as one: every follower would take it as new, popping it up, pushing it or printing it. Every follower treats the replay differently from what comes live (a desktop records it delivered, the relay counts what it missed), and as one message it's handled once, whole, where it arrives: no follower buffers notifications until it can tell the replay has ended. A core keeps 200 by default (`notifications.max-kept`), far under the 64 MiB a message may be.

### Rejected
- **One `notification` message each, flagged `replayed`, then a `ping` marking the end**: every follower kept a buffer and end-of-replay state, guessed the end from the first other message, and had a path for a flagged one arriving late

## Decision: the relay never asks for serve; only a forced command answers
Whatever ssh runs when the key isn't restricted is what the relay asks for. Asking for `serve --read-only` would get a read-only session from a plain key, and leave the relay's key a shell on the core; asking for `true` gets nothing from a plain key, so a session exists only where the core forces one, and a core that sends no hello is refused as unrestricted.

### Rejected
- **Checking the hello alone**: a hello the relay asked for proves nothing about the key
- **Probing for a shell** (running a command and expecting it to fail): one more command on the core, and it tests what a key can't do instead of relying on what it's forced to

## Decision: trusted proxies are a list in `relay.yaml`, loopback by default
A proxy's headers say whether the request came over HTTPS and from whom; only the proxy may say so. Loopback covers a proxy on the same machine; behind Docker's port publishing every request comes from its gateway, so the addresses to trust are mine to give, as one setting.

### Rejected
- **Trusting any private address**: anyone on the LAN could claim HTTPS and another client's address
- **Ignoring the headers behind Docker**: cookies never `Secure`, and every client sharing one sign-in backoff, so anyone could lock the admin out

## Decision: relays on Linux only
Like a server, a relay is a service on a machine that's always on, which is almost always Linux; its binaries are built for Linux (amd64, arm64) only, and the examples are a container and a systemd unit.

## Decision: server-rendered pages, nearly no JS
The relay is a Go server that already holds what the pages show, so it renders them: one layer, tested in Go with the rest of the relay, and pages that work with scripts off. A phone is the client, so pages that are plain HTML load fast and keep nothing in the browser. What only a script can do stays in small files: swapping in a page's fresh content when a core changes, the service worker a home-screen app needs, and moving around a core's graph (see "on a phone the graph is a map, and its legend a row of chips"). Moving between pages uses what browsers do without scripts: view transitions so a page doesn't flash, speculation rules so the next one is fetched before the tap, and static files cached for good under a version. Pages stay `no-store`: a page cached in the browser would still show a core's runs after signing out, and browsers that keep `no-store` pages for back and forward drop them when the session cookie changes. Sign-in is a plain form, guarded against other sites by the `SameSite=Strict` cookie and an origin check, with no tokens to manage.

### Rejected
- **A JS app on a JSON API**: two layers to keep in step, the API and the app that draws it, the app untested in Go
- **Reloading on a timer instead of the change stream**: pages either stale or reloaded for nothing
- **Reloading the whole page on a change**: a flash, the CSS and scripts asked for again, the stream reopened, and the focus lost
- **Cacheable pages for instant back and forward**: after signing out, back would show the runs again
- **CSRF tokens**: machinery for what the cookie's `SameSite=Strict` and the origin check already refuse

## Decision: times in the relay's time zone
The pages are rendered on the relay, which can't know the browser's zone without a script or a setting; the relay's `TZ`, set in each example, is the zone of the person who runs it, which is almost always the zone they read it in.

### Rejected
- **Converting times in the browser**: a script on every page, for what `TZ` already says
- **A time zone setting in `relay.yaml`**: a second way to say what `TZ` says

## Decision: the installed relay's colours are black
An app installed from Chromium on Android colours the system's navigation bar from its manifest, not from the page, and no browser yet reads a colour per scheme from a manifest. The pages follow the phone's light or dark setting, and the manifest names the dark colours for both `theme_color` and `background_color` (which of the two colours the bar isn't settled, and the launch screen is the other), so in dark mode the bar matches the page; in light mode the bar is black under a light page and the app opens on a black screen. An install keeps the colours it was made with until it's removed and added again.

### Rejected
- **The light colours**: a white band under every page in dark mode
- **A packaged Android app (a TWA), which can set the bar per scheme**: an app to build and sign, for a strip of colour
- **A manifest member per scheme** (Chromium's dark-mode experiment, `color_scheme_dark` in w3c/manifest #975): no browser ships it yet; once one does, it replaces this

## Decision: the relay pushes system notifications, filtered in its own code, missed ones counted by IDs
Every core streams all its notifications; what reaches my phone is the relay's choice, made in its own code: `system` ones only, so it never sends what a routine wrote, and later per subscriber if it needs to. It goes by membership, not by order: a core can write a notification stamped earlier than one it already wrote (a clock step, a remote's notification), and that one must still go out. What it has seen is the IDs the core replayed on the last connection plus each heard since, the newest 5000, as a stream keeps its seen IDs, so a relay that stays connected for months doesn't grow it. On the very first connection to a core, and on the first after the relay was upgraded from its window-following state (a `count` in its file, a one-time conversion of the relay's own state), it takes what was replayed as seen and pushes nothing, so adding a core (or a relay's first start) doesn't flood my phone with its history. After an outage the replay holds everything the core kept, so what was missed is known exactly: the newest 10 are pushed, and one summary gives the exact count of the rest.

What's to push goes into an outbox kept on disk with the seen IDs, and leaves it only once it was sent to every target, so a relay stopped mid-send sends it again rather than never: a repeat is better than a lost alert. A send a target refuses isn't retried: the core still shows it.

### Rejected
- **The core filtering for the relay** (a read-only session with only `system` ones): a rule about one client inside every core, the same for every subscriber
- **A window fetched on each signal, missed ones counted from its `count`**: a window holds 50, so an outage lost all but those, and the count was a difference of totals, not of what was missed
- **Pushing everything missed**: a long outage would bury my phone; the newest few and a count say the same
- **Pushing whatever was replayed on the first connection**: the core's whole history at once
- **Pushing what's newer than the last ID pushed**: one stamped earlier but written later would never go out
- **Marking a notification pushed when it's queued**: a relay stopping before sending loses it; and a queue in memory that drops what doesn't fit loses a burst
- **Retrying failed pushes**: a retry policy per target, for notifications the desktops show anyway

## Decision: one relay pushes, chosen by a `push` setting
Several relays may watch the same cores (one at home, one in the cloud), and I want each notification once. Each relay has `push` (on by default), and I turn it off on the others; they keep following notifications, so turning one back on doesn't send a backlog. Nothing else keeps two relays from both pushing: each has its own VAPID key and origin, so their subscriptions are different ones, and ntfy doesn't de-duplicate.

### Rejected
- **Relays agreeing among themselves who pushes**: a protocol between relays, for a choice I make once
- **Web Push's `Topic` as a safety net**: it replaces an undelivered message only on the same subscription, and another relay's is another subscription
- **De-duplicating on the phone**: the service worker can't see notifications another relay's subscription delivered

## Decision: pushes refuse loopback and link-local addresses, checked when connecting
A target is whatever URL is pasted on the Notifications page (or a subscription posted to it), and the relay sends to it from where it runs: next to my cores, and maybe on a cloud machine with a metadata service. So Web Push and ntfy requests refuse loopback and link-local addresses, checked by the dialer on the address it connects to, after DNS, so a name that resolves elsewhere when added can't reach them later. Private ranges stay allowed: a self-hosted ntfy on my network is the point of ntfy. Errors and logs show a target without its query and a refusal without its body: an ntfy URL can hold its token, and what a service answers isn't mine to keep.

### Rejected
- **Checking the URL when it's added**: DNS can say something else when sending
- **Refusing private ranges too**: no self-hosted ntfy
- **Holding the heartbeat to the same rule**: it's in my own `relay.yaml`, and a monitor on the relay's machine is a fair choice

## Decision: the heartbeat is fetched only after a test I send
The relay has no schedule of its own, and a heartbeat on a timer would say only that the process runs, not that a push gets through. Fetching it after a test that every target accepted says the whole path works, at the cost of a monitor hearing from it only when I send a test.

### Rejected
- **A heartbeat on a timer**: proves the relay runs, not that my phone hears from it

## Decision: a core is unreachable only after 2 minutes
A core that drops for a moment (a restart, Wi-Fi roaming, a laptop's lid) shouldn't buzz my phone twice; most such gaps are shorter than a minute. After 2 minutes unreachable the relay pushes once, and "reconnected" only after that, so a blip pushes nothing. Whether it was sent is kept with what the relay has seen of the core, so a relay restart neither repeats it nor misses the reconnection. These are the only notifications the relay makes: a core can't say it's unreachable.

### Rejected
- **Pushing as soon as a connection drops**: flapping pushes for every blip
- **A grace setting**: one more thing to choose, for a value nobody needs to tune

## Decision: Web Push built on the standard library
Sending Web Push is a signed JWT and one encrypted record (RFC 8291, 8292), which Go's `crypto/ecdh`, `crypto/ecdsa` and `crypto/hkdf` do in about a hundred lines. The relay holds the keys that reach my phone and is the part most exposed, so it adds no dependency for this, and its tests decrypt what it sends to prove it.

### Rejected
- **A Web Push library**: a dependency, with its own dependencies, for code that's short and fixed by the RFCs
- **Only ntfy**: browsers that can't run ntfy (an iPhone) would get nothing

## Decision: a push links to the relay as the browser saw it
The relay doesn't know its own address: what's in front of it (Tailscale, Caddy) decides. Each target keeps the origin of the page it was added from, which is the address I reach the relay by, and its links (ntfy's `Click`, the VAPID `sub`) use it. Web Push links are relative, opened by the service worker on its own origin.

### Rejected
- **An address setting in `relay.yaml`**: one more thing to set, and wrong when what's in front of it changes

## Decision: a routine is a hook on the built-in clock
A routine runs on its schedule, a hook on a stream's events, and both are run, missed, batched and recorded the same way. Seeing the clock as the built-in stream, one that emits computed events, makes that one model: an event is observed (an installed stream printed it) or synthetic (the clock computed it, so it can be computed again), and an occurrence is a hook's batch of events, actual (handed to the dispatcher) or expected (enumerated for next runs, gaps, backfill and catch-up). These are types (`occurrence.Observed`, `Synthetic`, `Actual`, `Expected`), not a flag checked by kind, so code that needs an observed event or an actual occurrence can't be handed the other: an occurrence's fields are its own, it's built only by `At`, `Of` and `Expected.Act`, and batching (`Actual.With`) merges observed events, asked for only by a trigger whose condition batches (a schedule's later occurrence replaces the earlier). What can't be typed stays a string: an occurrence's origin, and a gap's, from which a catch-up rebuilds its occurrence (a time, or the events its record kept). An interrupted run, whose occurrence wasn't kept, is recorded without one. Nothing asks whether an occurrence is the clock's: each event describes itself. The daemon had its own job struct copying `RunConfig`, checked cron itself, did the first start's window and the on/off spans in its own arithmetic, built dispatch entries and sorted them with a copy of the dispatcher's order; the next run, gaps and backfill each expanded cron separately. Now `occurrence` holds the arithmetic, `clock` only ticks hooks into actual occurrences, hands them to the dispatcher and keeps its state file, and the dispatcher owns its order. The clock hands a missed occurrence over before it saves its state and a due one after: a missed one recorded twice (the daemon stopping between the two) is recorded once, as history checks, while a due one is run at most once.

### Rejected
- **Keeping events in an occurrence's data map** (`Data["events"]`): every reader cast it back, and nothing said an occurrence held events or a time
- **A kind field on events and occurrences**: the distinction is real, and a type keeps each use honest

Since replaced, for its words, by "one runnable, one store, one folder and one verb set": the umbrella word is routine (`engine.Routine`), a routine on a schedule or on a stream's events.

## Decision: concepts inside the engine are checked for cycles, as guidance
Go forbids cycles between packages, not between the concepts inside one, and the engine is one large package. `make coupling` (`tools/coupling`, its own module, so release builds never see it) reads `core/internal/engine/concepts.txt`, which gives every non-test file one concept, and prints each cycle between concepts with the identifiers that cause it, and every file without a concept, with a fixed note on how to think about the fix (a package of its own, two concepts that are one, shared vocabulary for a leaf package) rather than moving a function to make it pass. It reports in `make ci` and in CI and never fails either: it's guidance for reflection, not a gate, because a hard rule about boundaries I don't fully understand yet would push toward the lazy fix.

### Rejected
- **Failing the build on a cycle**: it would reward moving code to silence it
- **An allow-list of known cycles**: it hides the boundary problem it's there to show

## Decision: trust holds only approvals; permissions and readiness are cut apart from it
The engine's trust concept held four things: approvals, turn-on, permissions and readiness, and it sat in cycles with hooks, streams and sign-ins. Now trust is only the approvals of installations (`trust.go`, with `LoadForEdit`, whose job beyond the lock is the snapshot before an edit), and it reaches only installations: `InitTrust` loads routines through the routines' store, not through hooks. Permissions is its own concept: checking, granting and reporting. What an installation declares it needs (`need`, `PermissionSource`) is part of the `Installation` interface, so it's installations'. Readiness is hooks': actions fill `Readiness` and triggers read it, and it asks trust and permissions, which sit below. Turn-on was never a concept, only leftovers: what a hook needs signed in and whether it needs turning on went to hooks, a hook's stream review and trusting with it to streams.

### Rejected
- **A readiness interface across concepts** ("what's wrong with you?"): it already exists as a hook's problems, from its action and trigger; the cycle came from the `Readiness` type, which is hooks' vocabulary
- **Permissions in plugins**: programs, hooks and streams declare permissions too, and checking (the OS, a probe process, `permissions.json`) and requesting (through the daemon) aren't plugins' business
- **The declaration vocabulary in the permissions concept**: every installation declares its needs, so it would make a new installations⇄permissions cycle

Since replaced, for `InitTrust`, by "nothing is trusted that I didn't trust": it's gone.

## Decision: runs and deletions call ordered lists, put together in one place
Runs called gaps and notifications after recording a run, and `Delete` called templates and trust to forget a deleted installation, so each pair depended on the other. Now runs call `afterRuns` (gaps, then the failure notifications) and `Delete` calls `forgetters` (its template install, settings, trust, secrets, memories) without naming them. Each concept defines its own observer or forgetter, with the words its error ends with ("but not its trust"), and `wiring.go`, a concept nothing depends on, puts both lists in order in one `init`. The order is the effects' order, so it's written once and read in one place: a deletion stops at the first forgetter that fails, which decides the message and what's left behind. A forgetter is handed what was deleted, read before its files went, since the secrets to delete are named by the installation. Forgetting an install never stops a deletion. A store that keeps memories says so (`memories`), replacing the store's own forget function.

### Rejected
- **Each concept registering itself from its own file's `init`**: the order would be the order Go happens to initialise files in, and the order decides what a failed deletion leaves behind
- **The lists as fields of the `App`, filled where it's built**: app is a leaf, and filling them there would make it depend on every concept in them; an `App` a test builds by hand would run none
- **A per-store forget function alongside the list**: two ways to say what a deletion forgets
- **Program notifications as an after-run observer**: a program's notices are sent when its process ends, before its run is recorded, and what was sent is part of that record

## Decision: watchers are streams
What a hook acts on was called a watcher; it's a stream, everywhere: the code (`internal/streams`, `streams.Stream`, `streams.Runner`), the CLI (`streams …`), the folders (`streams/`, `stream-data/`, `stream-state.json`), the settings (`streams.<name>.enabled`), the description file (`stream.yaml`), a hook's `on: {stream: …}` and the apps. The model is stream → events → trigger → occurrences → action, and the clock is the built-in stream. A stream's mode says how its events come:
- **poll**: a discrete stream, asked every interval for what's new since its cursor, so an event can reach its hooks up to an interval late. It reports only what its program finds when it's asked: something that appears and disappears between two polls is seen only if the program reports it that way (new since the cursor, say)
- **live**: a long-running process that pushes events as they happen (`mode: stream` would now say nothing)

A hook's trigger can't tell the two apart. What an install had under the former names is migrated once (see "what an earlier version left is migrated once, in one place").

### Rejected
- **Watcher**: it says the program filters what it sees, when it only reports what happened; what to act on is the trigger's
- **Feed**: it reads as a list to page through (RSS), not something that pushes or is polled
- **Event source, or source**: too vague: the clock and the streams were already called the dispatcher's two sources, and a source can be anything
- **Renaming only what people see**: the code and the docs would speak of watchers for what the app calls streams

## Decision: a hook is a trigger and an action; runs carry them out
Hooks and runs depended on each other: a hook fired and executed itself through runs, and the LLM action's session IDs and the retry seam lived in runs. Now a hook is a trigger and an action, enabled or paused, and hands them out; it has no verbs. A trigger is a stream and a condition (the clock and a schedule, or a stream and an event filter): it holds its stream as a part and asks it about replaying, health, permissions and pausing, and it turns an event into an occurrence. An action is a definition, a prompt or a program, with no running state; `slept`, the retry seam, sits with the actions. Runs carry out occurrences with an action, know what's in progress, stop runs and record them, and the operations are the caller's: a sample event (`automations fire`) goes through the hook's trigger and then runs carry it out (`App.RunEvent`), running now is a `manual` occurrence through the dispatcher, and stopping is runs'. The sample becomes an occurrence through the trigger, which checks that its stream declares its type, but the hook's `on.type` filter isn't applied to it, as before. An installation's record identity (`subject`, `subjectNamed`) is installations', so a plugin's notification asks installations whether its run is a hook's instead of reaching into runs. Which outside apps the routines need is its own concept, apps, and setup builds its own steps from it.

An occurrence's origin is `event` (the hook's own stream, the clock included), `manual`, `catch-up` or `backfill`, so "trigger" means only the hook's part. Whether waiting occurrences batch is the trigger's condition, and whether they can be replayed is the stream's. What was written stays as it was: one function at the storage boundary (`Actual.Stored`) writes an event from the clock as `schedule`, so occurrence IDs (`schedule:2026-…`), history, run status, the daemon's state and the contracts are unchanged, as are the JSON keys `trigger` and `triggerId`, and records written before match as they did.

### Rejected
- **A leaf concept for `RunResult` and `runContext`**: they're the action's argument and result, and `runContext` holds a `RunConfig`, so the leaf would depend on hooks and make a new cycle
- **Carrying whether a run is a hook's on the plugin host**: the host carries `plugins.Run`, built through `App.Connect`, which the CLI calls too; it would take a new field and a changed signature
- **Merging runs and hooks**: what's installed to run and how a run is carried out, stopped and recorded are two things
- **Moving `secretNameFree` to the add path**: adding is installations', and installations is the leaf; checking sign-in names from there would make installations and sign-ins depend on each other
- **All of `apps.go` in setup**: keeping apps open is the daemon's, not setup's; setup only makes steps of them
- **Keeping `schedule` as an origin**: it would say what the stream is, which the event already says, and every reader would branch on it
- **The hook owning `Fire` and `Execute`**: running is runs'; a hook that runs itself makes hooks and runs one loop

Since replaced, for the JSON keys, by "names say what a thing is, on the wire too" (`origin`, `occurrenceId`); for running now, by "one runnable, one store, one folder and one verb set" (one `run`, `App.RunNow` asking the trigger for the occurrence); for record identity, by "routines and hooks are one runnable, outside the engine too" (no run is a hook's).

Since "every hook the app owns belongs to a component, and only the loop writes", an action is one function type (`Action`), given a due and `submit`, the only way it changes anything; `Runner` is gone, and the dispatcher stops and awaits runs.

## Decision: the CLI asks the engine what it knows about installations
The CLI computed things about routines, hooks and streams that the engine also knows: a trust review read `trust.json` and compared approvals itself, rows checksummed programs and read secrets, `stop` decided what counts as running and ran its own wait loop, `automations create` and `update` parsed, checked tools and wrote the file, and refreshing the status after a command copied half of the daemon's setup record. Now each is the engine's, and the CLI parses flags, calls it, asks the person and prints:
- **review**, a new concept (`review.go`): `ReviewTrust` (built on `App.Review`), `InspectTrust` (the tools check, as it was: no timeout, unknown servers not skipped) and `ApplyTrust`; the review it shows is the routine's or hook's own `HookView`, with what trusting it approves filled in (since: one view per thing). It's a sink: it asks trust, hooks, streams, sign-ins and permissions, and nothing asks it
- **views**, a new concept (`views.go`): `ProgramInfo` and `ProgramSecret`; a sink too. Each thing's own view is now beside it (`Hook.View`, `Stream.View`, `ExternalApp.View`), and the CLI prints it as is
- **runs and gaps**: `RunStatus` and `Stop` (the 250ms poll, the one-minute wait and the error texts as they were), beside catch-up, since stopping one is gaps'
- **setup**: `RecordSetup`, which the daemon's pass calls too
- **hooks**: `AddRoutine` and `CheckHookTools` beside `AddHook` and `AddProgram`, keeping the add-time policy (30s, fail only on a tools error, warn when a server can't be reached)
- **trust**: its store is private (`trustStore`), so nothing outside the engine reaches `trust.json`; programs and streams read their record (`trustedRecord`) and their secrets (`secretEnv`) one way, and a program whose executable changed names its own trust command, so a program hook says `automations trust`

The CLI still names other internal packages, but only for vocabulary and contract types (`runstatus.Status`, `hooks.On`, `llm.CheckedTool`, …), never to compute something the engine knows.

### Rejected
- **Merging the add-time tools check into `Readiness.CheckTools`**: Readiness fails on any error, so `automations create` would fail while a server is down
- **The trust review in the trust concept**: hooks already ask trust, and the review asks hooks, so it would be a cycle; it's a sink of its own
- **`AddRoutine` in installations, beside `add`**: it needs the routine's work folder (`LLMConfig`, hooks'), and installations is below hooks
- **Using Readiness for the trust review's tools**: it would change `toolsError`'s text

Since replaced, for names, by "one runnable, one store, one folder and one verb set" (`RoutineView`; `AddRoutine` and `CreateRoutine`, no `AddHook`, `AddProgram` or `CheckHookTools`), "a view's dependencies are one list of rows, and each thing answers for itself" (`views.go` is the views' leaf concept: `ProgramView`, `ProgramSecretView`, the rows, actions and setup step) and "one description per thing" (`mcp.Tool` for `llm.CheckedTool`).

## Decision: the CLI's app commands call the engine
After installations, the CLI's other commands still did the engine's work: bug reports and log exports read history, the logs and the reports folder themselves, `update` held the update lock and decided what a detached or automatic update notifies, `doctor` decided what's wrong and how to fix it, `memory` applied the size limit and ran a model, `settings` knew which keys a program takes, and `templates install`, notifications, the status line, the daemon's stop event, the login path, `mcp connect` and the remotes' list read storage or config directly. Each is now the engine's, as it was, and the CLI parses flags, calls it, asks the person, opens the browser and prints:
- **reports**, a new concept (`reports.go`, with the daemon log's per-OS files): `ExportLogs`, `BugReport`, `LogsPath` and `RunReport` (a run's text is `history.Entry.WriteText`, which `runs show` prints too); `LogsOutput`, `LogFile` and `ReportOutput` keep their contract names. `--since` is parsed where the runs are collected (`ParseSince`), so which error wins is as before. A sink
- **doctor**, a new concept (`doctor.go`): `Diagnose`, with `DoctorOutput` and `Finding`; a sink
- **memories**, a new concept (`memories.go`): who has memories, the size limit, what a list shows and compacting (`ListMemories`, and `AddMemory` and `CompactMemories`, which check the routine themselves; the limit is `memory.Store.AddWithin`'s); the CLI still asks before saving a compaction
- **settings**: `OpenSettings` takes the config's path and loads no config; each call checks the program-key rule before the store loads, as before, and returns what it skipped, for the CLI to warn about after
- **update**: `Update` (the lock, the progress file, the detached and automatic rules, their notifications), `--ask` checking through it (`Check`), and the text both sides need (`DescribeUpdate`); `update progress`'s text is the CLI's, from the contract's states
- **the rest**: `InstallTemplate` (and the name a template installs as is its plan's), `Click` and `FromRemote`, `RecordStatusLine` and `SetStatusLine` (an empty command uninstalls), the Windows stop event and PID file inside `App.Daemon`, `AdoptLoginPath`, `ConnectMCP`, and `RemoteNames` and `RemoteCommand` (which says whether there's such a remote)

The CLI keeps how it runs itself (the status line's command, quoted for its shell) and the browser. Tests that replace the daemon log replace `engine.DaemonLog`, as they replace `engine.FindReleaseToken`.

### Rejected
- **Parsing `--since` in the CLI**: a build that takes no bug reports would then fail on a bad `--since` first
- **`OpenSettings` loading the store at once**: it would warn about skipped files before refusing a program's key, which it didn't
- **The status line's command worked out by the engine**: it's the CLI's own invocation, quoted for the shell the CLI runs it in

## Decision: packages only one other uses are nested in its `internal/`, and the CLI's concepts are checked too
Go's `internal` rule limits who imports a package, not who uses its values, so once nothing outside the engine names a package it can sit in the engine's own `internal/`: `clock`, `dispatch`, `installs`, `problem`, `signin` and `update` are in `core/internal/engine/internal/`, and `browser`, which only the CLI uses, in `core/internal/cli/internal/`. The compiler then keeps them there, where a rule in the docs only asked. The CLI's tests reach the two things they need from `update` (a release's asset name, a check's record) through `enginetest`. A package several use stays flat: vocabulary and file formats, and `trust`, whose `Surface` and `Trigger` the contracts name.

The CLI is one large package too, so `make coupling` reads `core/internal/cli/concepts.txt` after the engine's, and reports and never fails as the engine's does. Its concepts are layered: shell (a leaf), tools, forwarding, rows, then installations, runs, mcp and app, and root, which only registers the commands. Getting there took three moves, each a boundary that was in the wrong place:
- **a command as a tool** (`tools.go`): its schema, arguments and the process that runs it; the MCP server and `serve` both use it, so `serve` no longer borrows the MCP server's struct
- **`qualify` as a method** beside each CLI output type, called through a small interface; a short switch stays for types from other packages (history, notifications and the engine's), so forwarding names no row or run type
- **rows** (`rows.go`): the row types of routines, hooks and streams with their details and changes, their states, actions and cells, shared by the commands that list them and by forwarding

`--if-trusted`, the flag `serve` always adds, is forwarding's, beside the other flags only a remote uses. Item is now Installation (`engine.Installation`, the installations concept): anything I've installed and control.

### Rejected
- **Moving `trust` under the engine through aliases**: the contracts name its types, so an alias would only hide a package everyone already reads
- **Moving `update` with the CLI's tests importing it**: a nested package's only importers are its parent's; the tests' two uses go through `enginetest`
- **Keeping the type switch with every CLI type in it**: forwarding would name every output type, so every command and forwarding would depend on each other
- **One concept for the whole CLI**: it would hide the cycles the check is there to show

Since replaced, for `qualify`, by "one runnable, one store, one folder and one verb set": every output type qualifies itself (`Qualify`), with no type switch.

## Decision: the engine's surface stays as small as what callers need
Moving the CLI's logic into the engine grew the engine by more than it shrank the CLI: wrappers used once, two calls where one does, flags that only repeated what a caller already knew. Each now has one form: a helper used once is part of its caller (`PlanTemplate`, `Click`, `Diagnose`, `RecordSetup`); one call answers one question (`RemoteCommand` says whether there's such a remote; `InstallTemplate` installs any template and returns a routine's warning while a folder's failed record stays a log line; `SetStatusLine` uninstalls given no command); a method checks its own input (`AddMemory`, `CompactMemories`) rather than the CLI asking first; and a text only the CLI shows is the CLI's (`update progress`'s), or the type's it describes (`history.Entry.WriteText`). `problem` is the engine's alone, in its `internal/`, and the CLI capitalises its own sentences. `make coupling` loads each package for darwin, linux and windows and reports the cycles of their union, since per-OS files are concepts' too; it always exits 0 once it ran, so `make ci` needs no guard.

### Rejected
- **Asking the routines group whether a name is a program** (`App.Find`): a broken program isn't found, so `automations update` would treat it as a prompt; `App.IsProgram` asks the folder, as before
- **Failing `make coupling` on a cycle**: it's guidance, and a gate pushes toward the lazy fix

Since replaced, for `automations update`, by "one runnable, one store, one folder and one verb set": it goes through the routine store's add, and `App.IsProgram` is gone.

## Decision: apps are an installation kind that plugins, programs, hooks and streams name
Since replaced, for plugins, by "a plugin is a section of the config file; none is defined in code": programs, program hooks and streams name apps; a plugin no longer does.

An app something depends on (iMCP, Apple Mail, a daemon, a service) is installed once, as `apps/<name>/`: its `app.yaml` (running, start, stop) and its three scripts, with its own approval (`trust.ExternalApp`). Plugins (`pluginapi.App` among `Plugin.Dependencies`), programs, program hooks and streams (`needs`) only name it. The start script is the one way an app is opened, by the keeper, by a run and by `apps open`, so the engine has no per-OS opener: what opens an app on an OS is the script's, and the guide gives one for each. `stop` is required so an app has one shape for holds. The former `pluginapi.App` (an app's path, opened by the engine) was removed outright: the only other app built on the engine changes with its next pin, and two app models would live on otherwise. A needed app the build ships a template for installs itself, trusted, from that template: the template is the build's own, as a built-in plugin's compiled code is, and before this the engine opened the app's path with no approval at all. Opening and holding are one place around a run: its turn, where each app dependency resolves itself (`ExternalApp`).

Holds follow one rule: an app is opened again only when no hold of it is left, and only if it was running before the first. Holds of one app overlap, and exclude only runs that need it, so each is a lock that works across processes and survives a crash: a needing run holds the app's `in-use.lock` shared for its whole run, and a holder its own file under `holders/`, so a dead process's locks are gone with it and its hold counts as released. Whether the app was running is the `closed` record, written by the holder that finds none; any holder finding the app running stops it, so a stop that failed for one isn't skipped by the next; whoever finds no live holder (the last to release, the daemon's pass, or the next run to take a lock) reopens the app and clears it, under `guard.lock`, so two never act at once. A stop that doesn't quit the app fails the run and kills nothing: what the app would lose is the app's to say. Needing runs wait for holds, and holds for needing runs, as queued runs do, with the reason in their status. Openers outside a run (`apps open`, the keeper, plugin connects) take the same guard and hold `in-use.lock` while their start script runs, so a holder can't record an app as not running while it's being opened. Steps in a run's turn don't wait on `guard.lock`, which a stop or start script can keep for most of a minute: they poll as for any lock, so a stop request still ends them.

A run's program is in its own process group, so it outlives the CLI or daemon that started it, and a lock held only by them would end first: a holder killed with its daemon would let the app reopen under a program still working on its library. So the holder's file, and a needing run's `in-use.lock`, are given to the program, which keeps the lock until it exits. A `flock` belongs to the open file, which the program's copy keeps open; a Windows byte-range lock belongs to the process that took it and ends with it, so there the lock is the open file's share mode (`filelock.Take`), which lasts while any process has the file open.

A dry run takes no holds and runs no stop script; it still waits for and opens the apps it needs. A dry run is for trying something out, and an LLM routine's needs no trust: quitting someone's app for one, unreviewed, is more than a try should do. Skipping holds is one condition in the claims and one in the preparation.

### Rejected
- **Apps declared per declarer** (each plugin, program or stream with its path, process and scripts): the same facts repeated, a typo makes a second app, a script would be reviewed with each declarer, and plugins would carry per-OS shell text
- **Apps defined by plugins**: programs and streams couldn't name one, and an app two plugins need would be two
- **An app inside a program's folder**: other programs couldn't share it
- **Apps in the config file**: they run code, which wants a review the config doesn't have
- **Keeping `path` and the per-OS opener beside the start script**: two ways to open an app, and a rule for which wins
- **Keeping the former `pluginapi.App` as deprecated**: two app models to keep working
- **Installing shipped apps untrusted**: every iMCP user would have a new step after updating, for code that was already the build's
- **A run that both needs and holds one app**: what it needs open and what it needs closed can't both be true
- **Killing an app a stop script didn't quit**: it could lose what the app hadn't saved
- **One record of all holders, rewritten by each**: a crashed holder would stay in it; the OS lock on a file per holder goes away with the process
- **Recording the program's process to tell whether a hold is alive**: a process ID per OS, reused once it ends, where an open file's lock is already per OS and ends with the last process holding it
- **Dry runs holding apps**: an untrusted routine's try could quit an app
- **Holding apps for streams**: a stream runs for as long as hooks listen, which would hold an app closed indefinitely

Since "the daemon runs every run, so what runs are kept apart in memory", the claims on an app are the daemon's, in memory: the lock files, their liveness checks and the locks given to programs are gone, and an opener outside the daemon asks it. Whether the app was running, and a failed reopen, are state on the app's object, changed by the daemon and saved with it, not files.

## Decision: a dependency is what's depended on; a run meets its dependencies first
Permissions, sign-ins and a hook's stream were each checked their own way: permissions as needs merged by who declared them (`Source`), sign-ins as names an action reaches, the stream as a chain in its trigger, a program's secrets once more in its live checks. Each is now an `engine.Dependency` with a name and an `Unmet` problem, and whatever depends on things (`engine.Dependent`: every installation and hook) lists them, in the graph described in "a dependency is the thing itself, and the lists form a graph". Readiness, the health reset and the review read the same lists, and a run meets its action's before it waits for anything else (`Dependencies.meet`, in its turn after its routine lock), so it fails with the fix rather than midway. What declared one is the thing the walk came by (the dependent itself, or the plugin or stream it's in), named in a sentence by that thing ("its plugin cal"), as `by` in JSON.

Only a problem a run can't even try takes a routine off the clock or keeps a hook from listening. A missing sign-in says the outcome its run would end with (`needs-reauth`): it's shown in status, `doctor` and the review (status goes red before the run fails), and the routine keeps its schedule, its runs recording the outcome as before. The sign-ins gatherer reads every sign-in onto its object (signed in or not, and whether each secret is stored), the daemon holding one for every sign-in reached or not, so readiness, setup, `auth status` and program views read the objects and never the Keychain: a pass reads each secret once per sign-in. A command reads a secret at most once in its run (`secrets.Remember`), as macOS asks for each item it reads. A secret that can't be read isn't a problem of its own: the run that reads it fails saying so.

The health reset records each installation's unmet dependencies by which things they are (`unmet.json`, the daemon's own) rather than permission states, so a sign-in made or lost resets health as a permission does. They're dependencies, not permissions, so they're kept apart from `permissions.json`; the first check after updating has no earlier record and resets nothing.

### Rejected
- **A kind field on dependencies**, or a source per dependency: what a dependency is is its type, and who reached it is the path the walk came by
- **Taking a routine with a missing sign-in off the clock**: its runs already record `needs-reauth`, which is how it's found and fixed; skipping them would hide it from history
- **Keeping permission states in the health record**: a second record of the same changes, and sign-ins left out

Since replaced, for the record's keys, by "a view's dependencies are one list of rows, and each thing answers for itself": `unmet.json` names each thing by its name, not its Go type.

## Decision: apps are dependencies that resolve themselves
An app an action needs running or turned off (`ExternalApp`, its row's `Off` saying which) is a dependency like a permission, and it's met the same way, in the run's turn. The one difference is that it can do something about itself (`Resolvable`): a needed app takes its `in-use.lock` and opens, and a held one takes its holder file and quits the app (`App.hold`). Its `Unmet` reports only what resolving can't fix: an app that isn't installed with no shipped template, doesn't load, or isn't trusted. The app says the outcome the run would have (`failed`), so they show in status and the routine keeps its schedule, as a missing sign-in does. The turn sorts dependencies by name, so two runs take app locks in one order. The keeper resolves each needed app of what's on (`ExternalApp.Resolve`) and releases it at once, so it opens the app as a run would and never quits one; it tries and logs each app at most once every 5 minutes, whatever else is unmet for what needs it (a missing sign-in doesn't keep an app closed). A run that both needs and holds one app fails before its turn, as it would wait on itself. A shipped app is installed when a run or the keeper first needs it, not at the daemon's start, so an app nothing on needs is never installed. Waiting (`turnStep`, `waitError`) belongs to dependencies, which the run's turn and the holds both use. A hook stops hearing only on a problem a run can't even try; a stream with an unmet dependency isn't started, so its hook hears nothing anyway. An untrusted dependency's fix is the trust command of what depends on it (readiness knows it), which trusts it too.

### Rejected
- **Installing shipped apps at the daemon's start**: it installed apps for what was off, and a second path did the same as the run's
- **The keeper taking holds**: it would quit an app with no run of what holds it
- **The keeper skipping what has any unmet dependency**: an app nothing else stops from opening stayed closed for a missing sign-in
- **Asking each dependency's type in the turn**: `Resolvable` asks what it can do, once

Since "one actuator per app opens and closes it, and who claims it is a fact", an app no longer resolves itself: a run claims it, and the app's keeper makes it match.

## Decision: trust carries over to what's depended on
Trusting something also trusts each untrusted stream or app it reaches, wherever in its graph: its stream, and the apps it or its stream needs or turns off. The review walks the whole graph for them, not stopping at an untrusted stream as readiness does, so one yes covers the stream and its apps together; one that isn't installed, or can't be checked, has nothing to approve and is left out (it stays the routine's problem), and the yes records all its approvals or none. The review shows each, with what it runs and its checksums, and one yes records them all. The review marks each thing it trusts too on that thing's own view: an app in its `apps` (`trustedToo`, with its scripts' checksums, as `apps trust --json`) and its stream (`stream.trustedToo`), so a frontend that reviews with `--check --json` and then says `--yes` has shown everything the yes trusts. A view's `trusted`, its `turnOn` and the review read one list of the untrusted things it reaches (every path, not only the ones a check reads), so a frontend's plain Turn On never trusts what it didn't show, even an app behind a paused stream. A `--yes` answers with the view built again after trusting, not the review's with a few fields flipped. Trust goes the way dependencies do: trusting a stream or an app trusts nothing that depends on it. An untrusted app is unmet even while it runs, opened by hand: otherwise its review and trust skipped it, and once it quit nothing could reopen it. A review's `trusted` is false while it would trust anything too, as list and show say, since it may not run for real until then. Since a yes trusts what's depended on, something counts as trusted, and as needing no review to turn on, only while nothing it would trust too is untrusted: a frontend's plain Turn On runs `trust --yes --resume` without a review, and would otherwise trust an app whose scripts changed unseen. `--yes` itself isn't refused without a fresh `--check`, as the CLI can't tell whether I reviewed; the frontends offer the review whenever there's something to see.

### Rejected
- **Asking for each app's trust separately**: what the routine runs is reviewed in one place, and a hook trusted and on would still fail until a second review

Since replaced, for how the review is made, by "one trust review, over any installation". Since replaced, for where the review marks what it trusts too, by "a view's dependencies are one list of rows, and each thing answers for itself": `trustedToo` is on the row in the routine's `dependencies` (every routine view has it, not only the review), and an app's row there carries its scripts' checksums in the review. Since replaced, for `turnOn` on the view, by "routines and hooks are one runnable, outside the engine too": its `turn-on` action says it.

## Decision: a dependency is the thing itself, and the lists form a graph
A dependency is the thing depended on: an app (`ExternalApp`), a permission, a sign-in, a stream or a plugin (`Plugin`, a server by its name). It isn't a link to one: an app only some of a plugin's tools need is listed by the routine that allows one of them, not by a plugin that knows the routine's tools. A dependent has one list, `Dependencies`, with two columns: the dependency and `Off`, whether it's needed turned off. That column is all a dependent adds; only an app can be off: only what resolves itself can be off, and the walk refuses it once for anything else, rather than every other dependency answering that turned off isn't supported. An app answers both directions itself: on, it's installed, trusted and opened; off, resolving it is the hold (`App.hold`, quit now, reopened after), which stays its own concept.

A stream and a plugin are dependents as well as dependencies, so the lists form a graph: an LLM routine lists a plugin per server, the plugin its permissions, its sign-in and the apps its routine's tools use; a hook lists its action's and its stream, and the stream its own. One walk reads it, depth first, keyed by the row itself (every dependency is a comparable value, so a thing and its direction are their own key), and records each path a thing is reached by and whether that path is behind a dependency whose own check fails. The check reads the paths that aren't: a node's own check comes first, and only once it's met do the things in its list count, so a paused stream is one problem, not one per app behind it. Each problem is spoken from its paths ("its stream mail-watch is paused") and carries them (`Problem.By`, the things themselves), so a hook tells its stream's problems from its own by comparing the path with its stream, not by asking a problem's kind; a thing reached by several paths is one problem naming them all ("its stream mail-watch and its plugin imcp need the app mail"). Trust reads every path: an untrusted app behind a paused stream is still trusted with what depends on it. Before a run, its action's walk gives each thing once per direction, sorted by name (the order app locks are taken in), and each that can resolves itself; one needed both on and off is a problem naming both paths ("its plugin lens needs photos and its plugin shutter holds it closed"), not a deadlock. Nothing reads the walk by type: each dependency adds its own view to its dependent's (`describe`, into one `DependenciesView`: permissions, apps with `off` and `by`, and the sign-ins still missing), the run's turn asks only what resolves itself (`Resolvable`), and what depends on a thing is one index (`App.dependents`, every installation's walk, once per command), which an app's `neededBy`, a permission's, setup's steps and a stream's hooks all read. A stream that doesn't load still lists its sign-in, so the hook's review asks for it. A stream is one thing (`Stream`, by name): what a hook lists, its trigger's source, and what answers its own problems (paused, failing, or an app it needs not running or held closed, read from its own apps' views); the store's installation is a separate value, as an app's is. Output has one view per thing, wherever it's shown, defined beside the thing and returned by its own `View` method: an app's (`AppView`), a permission's (`PermissionView`), a sign-in's (`SignInView`), a plugin's (`PluginView`), a program's (`ProgramView`), a stream's (`StreamView`) and a routine's or hook's (`HookView`). `apps list|show|trust` and a routine's, hook's or stream's `apps` (needed and held, each with `off`) print the same `AppView`; a routine's or hook's list row, show and trust review are one `HookView`, and a stream's are one `StreamView`. What only one context shows (a file's source, script checksums, what changed since trusted, what a review would trust too) is optional and filled where it's asked for, and each view carries its ready-made fix command. Program, hook and stream files keep their `needs:` and `holds:` keys, read into the same rows as a plugin's `Apps`.

Since replaced, for how a problem is said, by "a problem lives on the broken thing, and status is a tree over the facts": a problem names its own thing ("the app mail isn't installed"), not the paths to it. Since "every node holds its definition and its state", the walk is over the objects' edges, not the lists: each object's edges are set from its list when it's defined, each carrying `Off`, and who needs a thing (a view's `by`, `dependents`) is the same edges walked from what's installed; nothing walks the definitions' lists again.

Trust records no consent. Trusting a dependent covers what it holds (a file's holds change its file, a plugin's are the plugin's), and a permission is granted or not: the OS asks, and readiness says when it isn't. Records written with `consents`, or the former `permissions` and `holds`, load with those fields ignored, so updating asks for no review.

### Rejected
- **Link objects** (a need of a thing, a hold of a thing): a second concept for every dependency, when the only thing a dependent adds is which way it needs it
- **`NeedsApp` and `NeedsTurnedOff`**: one app as two types, with a method (`appUse`) to tell them apart and a switch to sort them
- **The consent record** (`Approval.Consents`): every new kind of dependency asked whether it needs consent, with a change text and a migration; a permission the OS grants once to the whole app gained nothing from a review per routine
- **The via wrapper** (`reached`, `through`): a dependency reached through a plugin or stream wrapped with its path, unwrapped everywhere it was read; the walk knows the path without it
- **A third column** (needed by, reached through): what reached a thing is the walk's, not the list's
- **A kind on the walk** (a dependency's type, or a view's kind, deciding what's a stream): the walk asks a dependency only whether it's a dependent, and a problem's paths say whom it's about
- **A view of a dependency on a thing** (`AppDependencyView`, `PermissionNeed`, `SignInNeed`): a second shape for the same app, permission or sign-in, drifting from its own view
- **A shape per command** (a list row, a detail, a trust output for the same thing): five shapes for an app and four for a stream, each copied from the next by the CLI, and each frontend learning all of them
- **A Displayable interface returning `any`**: the contracts are generated from the concrete types, and nothing handles views generically
- **One list of every dependency's view in output**: a union of optional views, which every reader takes apart by which is set; a dependent's views are grouped by type instead, and the direction (`off`) and what declares it (`by`) are fields of the thing's view
- **A kind and name for what declares a thing** (`DependentView`): readers switched on the kind to phrase it, in Go and Swift alike; the thing phrases itself once
- **The declaring thing's whole view in `by`**: heavy, and recursive (a stream's view lists its permissions, whose `by` names the stream)
- **A walk with a flag** (checked or not): one walk records whether each path is behind an unmet dependency, and each reader takes the paths it wants

Since replaced, for output and for what the walk asks, by "a view's dependencies are one list of rows, and each thing answers for itself": a view lists every row in one `dependencies` list, with `off`, `by` and `trustedToo` on the row, not the thing's view; what depends on a thing is `dependents` on every thing's view; the walk asks nothing by type but whether a thing is a dependent and whether it resolves itself; only an app is ever off, as the declarations refuse anything else.

Since replaced, for what else it says, by "a view's dependencies are one list of rows…" and "one description per thing": a plugin lists only its tool-less apps (a tool's app is the routine's row), a stream that doesn't load lists nothing, a plugin's apps are among its `Dependencies` (no `Plugin.Apps`), a sign-in's view (`SignInView`, which `auth status` lists) carries its fix, and the trust records' former keys are stripped by a migration ("compatibility with earlier records lives in migrations").

## Decision: holds keep three known limits
Three gaps in holds stay as they are, each cheaper to live with than to close:
- **Holder files of dead holders stay** under `holders/`. They're bounded by the names of what holds an app, and their lock is gone with the process, so they count as released. Removing one is only safe under `guard.lock`, and a removal racing a new `Hold` of the same name would hide a live holder.
- **A deleted app's lock folder stays.** Deleting the app clears its `closed` record, and the folder holds nothing else that matters.
- **A holder can wait as long as needing runs keep overlapping.** It takes runs of at least two routines that need the app and never leave it free at once. A fair order would change the lock protocol and its deadlock ordering, and the wait is shown in status ("waiting for photos: a run that needs it running is using it").

### Rejected
- **Pruning holder files on release or recovery**: a race with a new hold of the same name hides a live holder
- **A queue of holders ahead of needers**: a new lock file and ordering rule for a wait that needs two routines that keep overlapping

Since "the daemon runs every run, so what runs are kept apart in memory", there are no holder files or lock folders left to prune; the third limit stays.

## Decision: whether an app runs is a script the app declares
An app said it was running when its process name was found (`pgrep -x`, or a Windows image name). Many apps run under generic names (Ghost is `node`, Minecraft `java`, a database `postgres`), several containers on a host can share one, and on Linux a container's processes are visible to the host's `pgrep`: an unrelated process made an app look running, so a hold failed with "still running" after its stop script, or an app something needed looked open while it was down, and such an app couldn't be described at all. So an app declares a third script, `running`, beside `start` and `stop`: exit 0 means running. What knows whether it runs is the app's own (its service manager, its container, a health check), as what opens and quits it already was, and the engine keeps no per-OS process lookup. The script is trusted like the other two (its checksum in the approval) and runs only once the app is: until then whether it runs is unknown, and it's handled as an untrusted app already was, unmet, its fix the trust command. It runs often, so actions (opening, quitting, waiting) ask it each time, what only reports reuses an answer for 5 seconds, the keeper asks once per app per pass, and it gets 10 seconds, not a start script's 30.

Installed apps from before name a `process`: they're migrated once to an engine-written running script equivalent to the former check, and stay trusted (see "what an earlier version left is migrated once, in one place"). The engine writes the script, so trusting it asks nothing the person didn't already trust: the same check, made by a file they can now read and change.

Only 0 and 1 are answers (running, not running), as `pgrep` has it (2 and up are its errors), so the scripts written for apps that named a process fit as they are. Any other exit code, a timeout or a script that can't start is an error: opening and holding the app fail rather than act on it, a hold never records it as not running, and reports say unknown. A buggy script exiting 3 while the app ran read as not running: a hold went on without quitting the app, and a run that needed it started a second copy.

### Rejected
- **Keeping `process` as an alternative to `running`**: two ways to say one thing, and the per-OS lookup the engine was rid of stays
- **A trust record that names a process approving an app with an engine-written script**: the trust package would know the migration's script forever; re-trusting once, on load, keeps the record's shape the app's
- **Memoizing per pass of the daemon**: some `App`s live for the daemon's life (its root `App` reports health), so a per-instance answer would never be asked again

## Decision: a program says how long it gets to stop cleanly
A stopped program got SIGTERM, then SIGKILL 5 seconds later, whatever it was doing. A hold ends when its program exits, so a backup that needs 30 seconds to write its checkpoint was killed partway and its app reopened while the work could still be running. How long a clean stop takes is the program's to know, so `program.yaml`, a program hook's `hook.yaml` and `stream.yaml` take `stop-grace`, a duration: 5 seconds unless given, as before, and at most 10 minutes, so a typo can't keep a stop waiting for hours. `stop` waits a minute plus that grace, so a program that takes all of it is still reported as stopped rather than as not ending. The daemon's own shutdown waits 30 seconds for its runs, then kills the process groups of every program still running (`programs.KillRunning`), so on that shutdown a program gets its grace up to those 30 seconds, and nothing outlives the daemon holding an app's lock. launchd is told to wait for it (`ExitTimeOut` 45 s in the daemon's LaunchAgent; its default, 20 s, killed the daemon alone first, leaving programs in their own groups behind); systemd already waits longer (90 s) and kills what's left in the unit once the daemon exits.

It isn't a field of the trust record, with no change text or consent of its own: a longer grace gives a program no new power, only a later kill. Changing it changes the description file, which asks for the program to be trusted again, as any change to its timeout does.

### Rejected
- **A grace per stop (a `stop --grace` flag)**: the stop's timeout and the daemon's shutdown would need it too, and it's the program that knows what a clean stop takes
- **No upper bound**: a stop could wait without end for a program that never exits on SIGTERM

## Decision: an app's last failed open stays a problem until an open works
The last hold's release cleared the app's "was running" record before its start script ran, so a reopen that didn't happen (the script failed or timed out, or the app lost its trust during the hold) left a line in the daemon's log and nothing else: an app nothing needs, a service closed for a nightly backup, stayed down unnoticed. Now the record stays until the app runs again, and every open of the app, whoever asks for it (a run, `apps open`, a plugin's connect, `keep apps open`, a reopen after holds), writes how it went on the app: its last failed open, why and when, or none once one works (one finding it running included). Whoever checks the holds (the daemon's pass, a released hold, a needing run) clears the record once the app runs, by any means, and otherwise tries again once the last failure is 5 minutes old: the keeper's pacing, so a broken start script isn't run every 30 seconds. The failure is the app's own state, not a run's: it's shown where an app's state is (`apps show`, `doctor`, setup) as an `error`, "the app X couldn't be opened: …", fixed with `apps open`, and it's told once, when it turns the app red: retrying every 5 minutes shouldn't notify every 5 minutes. It lasts while something tries the app again by itself: `keep apps open` clears it for an app that nothing on keeps open and no reopen waits for, so turning `apps.keep-open` off, or the routine that needed it, clears it. An app no longer trusted or installed isn't tried, and shows that instead. Deleting the app forgets it.

### Rejected
- **Retrying on every pass**: a start script that fails runs every 30 seconds, for as long as nobody looks
- **Making it a problem of what held the app**: the hold is over, its run succeeded, and the app is what's down; the holder may not even run again
- **A failed reopen and a failed keep-open as two states**: one fact about the app, with two texts and two clearing rules, and an open that worked cleared only its own
- **Keeping the failure in the "was running" record**: an open by `apps open` would write that record outside the guard, racing a new hold

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", `keep apps open` and `reopen held apps` are one state reactor on each app, `keep <app> open`, which hears what `check the apps` reads of it every 30 seconds; its 5 minutes between tries are unchanged. The reading is only whether the app runs: whether it's kept open follows from settings and what's on, so the reactor works it out as it runs, and whether a stream needs it running from the graph's edges, so the app's definition works it out; neither is kept as state, where it would go stale between readings. The reactor writes nothing of the reading: it opens the app, and the next reading sees it running.

Since "one actuator per app opens and closes it, and who claims it is a fact", the failure is the keeper's failed run, `can't keep <app> open: …`, an `error` on the keeper below the app, and the "was running" record still stays until a reading finds the app running with no hold. `appOpenFailed` and the app's `openFailed` state are gone; a `reopen-failed` file an older version left is dropped by its migration, and the keeper tries again.

## Decision: one actuator per app opens and closes it, and who claims it is a fact
Three things opened an app (a run's turn, `keep <app> open`, `apps open` and a plugin's connect), each checking and starting it itself, so two could start it at once (5a put a lock around it), and who used or held an app lived in a guarded object beside the graph (`apps.Claims`) that no mutation wrote. Now who uses an app and who holds it closed are facts on its node (`claims`, in memory), which the loop applies whole as a run, `apps open` or a plugin's connect claims and lets go (`appsClaimed`, `appsReleased`); a claim that meets the opposite claim is refused, and a run waits and claims again. The one thing that runs an app's scripts is its actuator, `keep <app> open`, which the app's node brings with it: it hears the node, works out from memory whether the app should be open, closed or left alone, and makes it so. The dispatcher, as it lets a run through, asks `check the apps` for the run's apps, submits the claim, waits for the keeper's run the claim woke (it runs no keeper itself, so one claim starts an app once) and has the apps read again, and does the same as the run ends; a keeper's failed run fails the run. The keeper's failure is its own problem, an `error` that's told, since what it keeps in line is the outside; a failed run tries again 5 minutes later, and once nothing wants the app open, that run has nothing to do and succeeds, which clears the failure.

The keeper hears its app's node, readings included, where the tablet wakes an actuator only by a controller's decision: keeping an app open has to act when the app dies, and then only the reading changes. What the rule protects still holds: an actuator writes no memory, so it closes no loop inside the app.

### Rejected
- **A controller per app turning readings into decisions**: a second component per app whose only job is to wake the first
- **The run polling the app's reading until it's as it needs**: a run waiting on a reading 30 seconds old, or asking the sensor in a loop, where the keeper's run says when it's done
- **Claims in order, granted to the oldest first**: a fair queue changes who waits behind whom, for a wait shown in status that needs two routines overlapping
- **The keeper writing that it opened or closed the app**: an actuator writes no memory; the next reading says it

## Decision: what a node keeps in line outside is an actuator it brings, and a background update is told by a reporter
State reactors were hooks a node owned beside it, which wrote memory when they had to (`ask for the <permission> permission` wrote `permissionAsked`), failed as an `attention` problem on their node, and were found by a check of their own (`reactsToItsState`). Now each is an actuator the node brings (`bringsComponents`), below it, which comes and goes with it: `install updates`, `connect the MCP server` and `ask for the <permission> permission`, beside `keep <app> open`. An actuator writes no memory. Its failed run is an `error` on it, told once, with a fix when there's one (`mcp connect`, `apps open <app>`), since the outside isn't as memory says. The permission's actuator hears nothing: a request over the socket writes the request, runs the actuator and waits for it, and then writes that the OS was asked, as one of the four things that submit.

Since "one stream for changes to the state", the permission's actuator hears the permission's request, a node of its own that only a request changes, and nothing writes that the OS was asked.

`<app> updated to <version>` was written by the update process itself, after it installed, into an inbox it reached through the daemon it was replacing. Now the update writes in its progress that it ran in the background, and whether by itself; the update node takes in one that installed as `read the update` reads it, keeps when it did in `state.json` so it's taken in once, and shows it in the status as `updated`. The reporter `tell of updates` tells it once, as `tell how catch-ups ended` tells a catch-up.

### Rejected
- **The permission's actuator hearing its node, and asking when a request isn't yet asked**: every check of the permission would wake it, and only writing "asked" stops it asking again, which an actuator can't do
- **The change events typed by the mutation that made them, so the permission's actuator hears only requests**: a second kind of event on every node's stream, for one actuator that a request over the socket can run itself
- **Telling of an update when its progress first reads installed**: a daemon started again reads it again, and one that starts after the update finished never sees it change
- **Actuators keeping their node's severity (`attention`)**: a component's problems aren't told, and the outside not being as memory says is what a red is for

## Decision: a reading that changes nothing wakes nothing, and an actuator asks to be run again for what only time changes
A sensor's reading that found what its node already held was applied without being saved or judged, yet everything that heard its node still ran, every time a sensor ran: `keep <app> open` every 30 seconds per app, `install updates` every 30 seconds, `connect the MCP server` every 5 minutes. Three of them relied on it, for what only time changes: a keeper's retry 5 minutes after it failed, an update that waited for runs to end or for a failure to age, a connection to try again. Now a reading that changes nothing wakes nothing, as the tablet says, and the retry is the action's own: when it fails (or, for `install updates`, while it waits), it asks the dispatcher to run its hook again after a pause (`Due.Again`: 5 minutes for a keeper and the MCP connection, a minute for the update), and the dispatcher runs the same due again then. A due for that hook that comes first, a change to its node or a run by hand, runs in its place, and the daemon stopping ends the wait. Each try is a run of the hook, so a failure that persists is one problem on the actuator, told once, and a try that works clears it. Nothing paces a keeper any more: whatever wakes it before the pause is up is a change, worth trying at once.

### Rejected
- **A twin on the clock for each actuator, sharing its action**: a second component per actuator, with its own hook, a lock between the two and one record of runs to share, for a retry the action can ask for itself
- **The action waiting inside its run before it tries again**: its hook stays busy while it waits, so a run claiming the app waits behind the pause for a keeper it needs at once, and a failure isn't recorded until the waiting ends
- **A reading that confirms a mismatch counting as news**: what a sensor reads would then depend on what an actuator last did
- **Only the keeper retrying**: an update waiting for runs to end, and an MCP connection that failed, would wait for the next reading that changes

## Decision: what an earlier version left is migrated once, in one place
Someone may update from any earlier version, so an update never breaks what it finds: former folders, file names, keys in files and records, settings, enum values and secrets' names. Each such change is a migration (`engine/migrate*.go`) that converts what it finds to the current shape once, when the app or its settings load, and the rest of the code knows only current names and shapes. `<data>/migrated` counts the migrations done, so a load where all have run costs one read; each is idempotent, and the count is written only once every pending one worked, so a failure (an app whose running script's name is taken) is tried again on the next load and logged by the daemon at its start, while commands stay quiet. A file a migration rewrites keeps the trust and template install record it had: what was trusted (its record approving the former file) is trusted again as it is now, and an install that matched its template still does. A stream's secrets move to their current keys in the keychain, so nobody signs in again.

What can't be converted isn't kept: an older program reading `PA_WATCHER` or an event's `watcher` key (both are `stream` now), a template that still says `watcher.yaml`, `mode: stream` or `on: {watcher: …}`, the hidden `watchers` command and `watchers_*` MCP tools, `--kind watcher`, and the former sign-in names (`anthropic`, `local`, `openai-compat`), which are input, not state. Output no longer carries `watcher` beside `stream`, and the remote protocol went to 2, so a core or relay from before refuses another clearly instead of failing on a command it doesn't know.

### Rejected
- **Reading former names wherever records are decoded** (as it was: `former.Unmarshal` on ten types, dual-written fields, aliases in settings, sign-ins and the CLI): every decode path and reader carried the history, and nothing ever finished migrating
- **Deleting the migrations**: an install that skipped versions would lose its streams, trust, settings or sign-ins
- **Trying every migration on every load, with no count**: moving secrets asks the keychain each time, and every command would pay for it
- **Writing former names too, for a downgrade**: a version can't know what a later one will rename, and it kept both shapes alive in every file

Since replaced, for how a failure is retried, by "a migration stops at its first failure, and a process tries once": the count no longer waits for every pending step.

## Decision: the tray's types are generated from the core's
The tray and the windows app read the core's JSON through types `make contracts` generates (`autonomator-tray/internal/contract/types.gen.go`) from the same Go types the contracts come from, named as `openapi.yaml` names them, as the Swift app's are generated from `openapi.yaml`. Hand-written copies drifted: five shapes for a hook and four for a stream, a rejected concept's name (`Source`), and a test that only checked each field existed in a schema. The per-command schemas in `contracts/cli/` reference their types under `$defs` rather than inlining each one wherever it appears, which also lets a type refer to itself (a hook template's `withStream` is a `TemplateInfo`).

### Rejected
- **An OpenAPI generator in the tray's module**: a dependency and a second reading of `openapi.yaml`, when the core already has the types
- **A public Go package of contract types the tray imports**: the core's types would become an API for the tray, and the tray stays independent of the core module

## Decision: the frontends call the CLI through a client generated from `cli.yaml`
`make contracts` writes a client for each frontend from `cli.yaml` (`autonomator-tray/internal/cli/commands.gen.go` for the tray and the windows app, `AutonomatorUICore/Commands.gen.swift`): a function per command, named after it, taking its arguments and its flags typed, and answering with its `--json` output in the generated types. About 70 hand-written wrappers, each a list of arguments typed out again, were the commands said a third and fourth time; a flag renamed in the core broke them only at run time. Now it breaks the build. Every command answers its `--json` whatever its other flags (`runs show --open` included), so the client has one shape. Lists decode each item on its own in Swift, as notifications already did: one item this build can't read no longer empties a screen. A view's actions stay as they are; they say which actions apply now.

### Rejected
- **Generating from `openapi.yaml`'s `paths`**: the commands aren't HTTP; `cli.yaml` already says each one's arguments, flags and output
- **A hand-written client checked against `cli.yaml` by a test**: still every call written twice
- **Only the commands the frontends call**: a list to keep, when a function nobody calls costs nothing
- **One shared definitions file the per-command schemas refer to**: every reader of a schema would need to resolve another file
- **Screens running only the commands each view offers**: views are for structured data the CLI doesn't otherwise give, not a second API; the typed client of every command is the API

Since replaced, for the example, by "a template brings templates, in one list": `withStream` is `with`, a list of `TemplateInfo`.

## Decision: one readiness, and problems as values
Whether something may run, is trusted, is on or needs turning on was worked out in several places that disagreed: the keeper's "is it on" ignored an untrusted app it needed, a hook's turn-on step looked only at its stream's trust, and whether a hook hears ran its checks again. Now `App.Assess` works it out once (`Readiness`): its problems, the untrusted things it reaches on any path, and whether a problem keeps it from running, and everything reads that.

A problem is a value: what's wrong, its fix, the thing it's about (`About`) and the path that reached it (`By`). It's phrased only when shown, so nothing parses it back: a hook tells its stream's problems by their path, and run status keeps a hook's own problem and its stream's apart rather than joining them and trimming the stream's back off. Whether a run can still try is the thing's answer (a sign-in ends the run `needs-reauth`, an app `failed`), not an empty outcome; whether trusting fixes it is the thing's too (a stream or an app says it's untrusted), not a name on the problem. A stream's failing is its trigger's own report, apart from what keeps the hook from hearing, so a failing stream keeps being started. The health reset records which things are unmet, not their words, so rewording a problem resets nothing. A trust record's parts (a surface, a program, a stream, an app) each say what they are and what changed since the record; a change from one to another says both ("is a stream now, not a program"), and a stream's approval is its own type rather than a program's with events added.

### Rejected
- **Flags on the problem** (`Untrusted`, an empty `Outcome` meaning it blocks): each reader decided by whether a string was set, and the dependency it was about was lost
- **A kind of problem as a type per case**: a type switch in every reader, where the thing it's about already answers
- **Joining a hook's and its stream's problems in run status**: one fact in two fields, the second derived by text, and split again by trimming

Since replaced, for `Readiness` and run status, by "one trust review, over any installation" (readiness is problems only) and "one description per thing" (`problems` are values, one about the stream marked `stream`). Since replaced, for the problem's shape and readiness, by "a problem lives on the broken thing, and status is a tree over the facts".

## Decision: what an installation is answers for itself; the engine has no kinds
The engine classified one installation four ways: a store's noun and group, a `Kind` (`llm` or `program`, with `Written`, `ParseKind` and `Kinds`), and a `subject` carrying both to where runs were recorded; a program knew whether a routine, a hook or a stream owned it (`programs.Program.Kind`) and a prompt whether it was a hook's (`routines.Routine.Hook`), only to build a settings prefix, which was built in six places; templates kept a third copy of the nouns (`templates.Kind*` and a file-to-kind table); the `appState` enum was switched on in the app, its holds and setup. Each was a question asked of the thing's class and answered by the caller. Now the thing answers. An action says what differs between a prompt and a program: its part of a view (the `kind` word, which nothing decides by), whether it has memories, whether it can run without a model, what a report calls it and what its runs record. The store that owns a routine, hook or stream gives its settings and secrets their keys (`Store.Key`, the one place a key's prefix is made); a store says which description files are its own and reads a template of its kind, so a template's `kind` is its store's noun and an install record needs none. Stores share a group (`engine.Group`), the namespace a name is unique in and the command tree it's under; whether records are a hook's is the group's answer, for the outputs that still carry `hook`. An app loads once into its problem (not installed, doesn't load, not trusted) and its view, which setup's app steps read; a permission gives the OS page that grants it from the problem it's about; a usage report carries its own fix. `automations list|check --kind` and `automations create --kind` stay inputs, filtering on the word the view shows.

### Rejected
- **A kind enum with phrases and parsers**: every reader switched on it, and two of the four values (a stream's and an app's `program`) meant nothing
- **The owner's kind on its parts**: a program asking who owns it to pick a prefix; the owner already knows its key
- **A noun table in templates**: a second copy of the stores, kept in step by hand
- **Recording the hook flag from the name** (`subjectNamed`): the run's Hook knows it, and one that doesn't load has a status entry already
- **Keeping `kind` in install records**: the template it names says it, and a record whose template changed kind would say something false

Since replaced by "one runnable, one store, one folder and one verb set": no group and no hook flag, one routine store with one prefix, and the `kind` word and `--kind` gone (a view says what its action is `called`).

## Decision: a sign-in is whatever owns secrets, by its name
A sign-in was a name and a kind (`remote`, `local`, `in-process`, `api-key`, `token`, `program`, `hook`, `stream`), so two things could share a name: lookups took both (`FindOf`), `auth login` took `--kind`, a fix printed it, setup asked twice, and a stream that didn't load invented a sign-in of kind `stream`. Adding something with secrets already refuses a sign-in's name, so a name names one sign-in: a backend's key, a plugin (an in-process one's declared secrets, a server's keys and OAuth) or an installation with secrets, each answering its own. A key signed in to elsewhere (Codex's) is a sign-in that says where, instead of a side table of messages. `auth login` has no `--kind`, and the frontends pass none.

### Rejected
- **A deprecated `--kind` that does nothing**: the frontends were its only users, and they change with this
- **A kind kept for display**: no frontend shows it
- **Refusing clashes in the sign-in list**: what's added already refuses a taken name, so the list never has two

## Decision: plugins are one list
Since replaced, for the app's own plugins, by "a plugin is a section of the config file; none is defined in code": the list is the config file's servers and accounts.

A plugin existed three times: the app's `pluginapi.Plugin`s, the config's servers (a bare spec, with their permissions in a side map that the engine consulted first) and accounts (patched into both). Now `config.Load` reads the file as it is, and the plugins package makes one list of `pluginapi.Plugin`: the app's own; each `mcpServers` entry as `External` with its permissions (one named like a preset replaces the preset's server and permissions); each account, its plugin under its name. What differs between a server and Go code is answered where it's asked (connecting, its sign-in, taking a routine section), not by `InProcess != nil` across the engine and the CLI. A plugin that uses another (`InProcess.Uses`) has it as a dependency, so its sign-in, permissions and apps are reached through the graph, instead of the routine's server list being widened. `pluginapi` doesn't change.

### Rejected
- **Methods on `pluginapi.Plugin`**: public API for questions only the engine asks
- **Widening the routine's servers with what its plugins use**: a second dependency mechanism beside the graph, and the problems spoke of the routine instead of the plugin that needs it

Since replaced, for `InProcess.Uses`, by "a view's dependencies are one list of rows, and each thing answers for itself" (`pluginapi.Server(name)` rows, `InProcess.Dependencies`), and, for a config entry replacing a preset, by "one description per thing" (its permissions are added to the preset's).

## Decision: names say what a thing is, on the wire too
The key `trigger` held where a run or a gap came from, though trigger is a hook's own concept; `trust.json` kept every installation under `routines`; generated types had names that said nothing outside their package (`Summary`, `Entry`, `Result`, `State`, `Report`, `Window`, `Info`, `RunStatusRoutine`). The keys are `origin` and `occurrenceId`, the trust records `installations`, migrated once (history, run status and trust); generated types are named for what they are, through the contract's component names (`RunRecord`, `RunSummary`, `AgentResult`, `SettingState`, `UsageReport`, `RunStatusEntry`, …), without renaming Go types that read well in their package. A core's output changed, so the serve protocol is 3, and a core or relay from before refuses another clearly.

### Rejected
- **Reading both keys**: every reader would carry the former name; a migration converts it once
- **Renaming the Go types**: `history.Entry` and `usage.Report` read well where they're used; only the generated names, read without their package, needed to say more

Since replaced, for `trust.json`, by "trust.json keeps 6.6.0's shape": its records stay under `routines`.

## Decision: routines and hooks are one runnable, outside the engine too
The engine ran routines and hooks as one `engine.Hook`, but everything around it split them again: two command trees with the same commands, six finders (`Find`, `FindHook`, `FindIn`, `FindAny` patching `automations trust <hook>`, …), a `Hook` flag on change outputs, gaps, setup steps, notifications, clicks, run history and run-status reasons, run status's `routines` and `hooks` lists with every loop written for both, doctor's routine walk and its copy for hooks, setup walking routines for problems and hooks only for turn-on (so a hook's problems never became setup steps), and the CLI's `rowKind` with a table of commands per kind. Now the hook store is in the `routines` group (its settings keep their `hooks.` prefix), so one finder by name (`App.Runnable`), one list (`App.Runnables`) and one tree (`routines`, with `hooks` a hidden alias) serve both; run status has one list (schema 3, an older file's `hooks` moved in by a migration, and `red.json`'s `hook:` keys with it); doctor and setup walk them in one loop. What differs by what starts it is the trigger's: its noun (`Hook.Noun`, a routine or a hook, for findings and reports), the actions only it allows (run now on a schedule, fire with a sample event on events), and its refusal of the other's (`start` and `run` of a hook, `automations fire` of a routine). Adding stays two commands (`automations create`, `automations create`): a routine may come as text from Claude, a hook only from a path in a terminal. Interactive setup runs each step's own commands, asking its question before the first that changes something, instead of a switch on the step that hard-coded `automations trust`. A view lists its actions with their commands (`engine.Action`), worked out beside the view from what it is, so no frontend maps an action to a command or chooses a tree: a remote's row keeps those whose command its core takes from here, with its name qualified. `turnOn` left the view: its `turn-on` action says it; run status keeps its own `turnOn`, which its health rules read back from the file. The change outputs are one `Change` (`name`, `path`, `enabled`) for routines, hooks, streams and apps. The serve protocol stays 2: this release changes it once, with the migrations, and remotes of an older release refuse it. Doctor now counts a skipped last run for a routine as for a hook, as health already did; a problem's headline is "<name> can't run" for both.

### Rejected
- **`hooks` as a tree of its own over the same commands**: two names for every command, its MCP tools twice, and a frontend choosing between them by kind
- **Merging `automations create` and `automations create`**: the file could say which it is, but Claude may create a routine from text and must never add a hook; one command would carry that exception
- **Each command returning the view after the change**: deletes have none, and the frontends read the list again anyway; one small shape for every change is shorter to explain
- **Recomputing a remote row's actions from its fields**: what can be turned on is the remote's own readiness, which its row doesn't carry; filtering what it offered keeps one rule
- **`automations check` returning `HookView`s**: a broken file has no view, and its `ok` counts an untrusted routine as a problem where the view doesn't; its row stays, without `kind`
- **Streams' and apps' trust through the runnable's review** (`ReviewTrust(Installation)`): their outputs are their own views and they have no resume; they share the one printer of what runs (executable, checksum, arguments, secrets, events) instead
- **Regenerating run status instead of migrating it**: the daemon rewrites it from what's installed, but a hook's last run lives only in that file, and would be lost until it ran again

Since replaced, for storage, naming and running now, by "one runnable, one store, one folder and one verb set": the hook store, its `hooks.` settings prefix, the `hooks` alias, `Hook.Noun`, `start` and `automations fire` are gone. The reason to keep `automations create` and `automations create` apart stands, with the split restated there. Since replaced, for the protocol, by "compatibility with earlier records lives in migrations" (it's 3), and, for `automations check`, by "one description per thing" (it returns routines' views).

Since replaced again, for the commands and what people see, by "a hook in code, routines and hooks for people": the `hooks` tree, `start` and `automations fire` are back, over the one `Hook` and its one finder per store.

## Decision: one runnable, one store, one folder and one verb set
Routines and hooks were one `engine.Hook` that everything around it split again by where it was stored: three stores (`programStore`, `llmStore`, `hookStore`) in three folders with three file names (`routines/<n>.prompt`, `programs/<n>/program.yaml`, `hooks/<n>/hook.yaml|hook.prompt`), data under `program-data/` and `hook-data/`, settings under `routines.` and `hooks.`, secrets under `program/` and `hook/`, a `kind` (llm or program) on views, records and filters, a parser with a `hook bool`, four settings tables, `IsProgram` for `automations update`, two verbs to run now (`run`/`start` on a schedule, `automations fire`/`fire --detach` on events) and a `hooks` alias. Every reader that needed a key, a folder, a secret or a noun asked the store and got a kind back, so "is it a hook" kept coming back. Now the umbrella word is routine: `engine.Routine` (`RoutineView` in the contract) is an action (a prompt or a program) with a trigger (a schedule, nothing, or a stream's events). Every routine is a folder, `routines/<name>/`, holding `routine.prompt` (a Dotprompt file) or `routine.yaml` (a program's keys) beside its executable; what sets it off is keys in that file (`schedule`, or `on` with `batch` and `rate`). Its data is `routine-data/<name>/`, its settings `routines.<name>.<field>`, its secrets `routine/<name>/<secret>`. The trigger and the action each say which settings they have (`settings.ScheduleFields`/`EventFields`, `PromptFields`, beside `EnabledFields` and `RunFields` that every routine has); the prompt parser takes every trigger key and the routine's own parse refuses what its trigger doesn't take (a schedule and `on`, `rate` or `batch` on a schedule, `parameters` on events). `kind` is gone: a view says what its action is called (`called`: prompt or program), for showing only. One verb runs now: `run <name> [--event <file>|--event-json <json>] [--detach] [--dry-run]`; the trigger refuses what doesn't apply (a schedule refuses an event; events need one, and say how to give it). A view's `run`/`dry-run` actions are `run <name> --detach` and its `fire`/`fire-dry-run` ones `run <name>` given `--event-json`. `automations update` goes through the routine store like `automations create`. One migration step moves what an earlier version left into this shape (folders, files, data, `hooks.` settings, `program/` and `hook/` secrets), keeping trust, enabled state, history, settings and template installs; the migrations before it read the former folders by their own former names.

Each kind of installation is a small `Store` (load, add, remove, its template files and words) implemented beside it (`routineStore`, `streamStore`, `appStore`), replacing a struct of function fields filled by eight `init()`s and `Group`/`as[T]`/`findAs[T]`; the three stores are assembled once in `wiring.go`, as the ordered effects are, so `installations` names no store's type. Which commands a remote is served, which aren't MCP tools and what a tool adds after it ran are annotations on the commands (`served`, `notATool`, `annSignsIn`, `annPlainText`, `annAfterTool`, `annFileOut`), not tables keyed by command path; each output type qualifies itself for a remote (`Qualify`), instead of a type switch in the CLI.

### Rejected
- **Keeping three stores with a group and one finder over them** (as #128 left it): the model said one runnable and the storage said three kinds; every new reader asked which
- **A folder per trigger or per action** (`routines/` and `hooks/`): the split is two by two, so either cut repeats the other in every reader
- **`run` for a schedule and `fire` for events**: two verbs for "run it now", each refusing the other's case; the trigger answers whether an event applies
- **Separate commands for what Claude may add and what only I add**: since replaced, see "Claude adds any automation; trust is the gate"
- **The stores assembled by `init()`s in each file**: the order they run in and which fields each sets were the reader's to work out

Since replaced by "a hook in code, routines and hooks for people" and "two stores, each with its prompts and its programs": the umbrella name in code is `Hook` (`HookView`), routines and hooks are two stores again (`routines/` and `hooks/`, each with `prompts/` and `programs/`), data, settings and secrets keep their 6.6.0 names, and the CLI and MCP tools are 6.6.0's (`start`, `run`, `automations fire`). The reason to keep `create` and `add` apart stands.

## Decision: nothing is trusted that I didn't trust
A routine was trusted "at first use" while `trust.json` didn't exist (`firstUse` on the LLM store), and `InitTrust` wrote that file approving every LLM routine installed, on every real run, edit, resume and pass of the daemon. That covered routines from before trust existed, but every version this repo has released (from 2.0.0) wrote `trust.json` on the daemon's first pass, and the migration chain upgrades only from those versions, so no supported upgrade lacks it; what remained was a hazard: a deleted `trust.json`, or routines copied into a fresh data folder, made every LLM routine trusted without a review. Now a missing `trust.json` means nothing is trusted, and nothing writes it but trusting something.

### Rejected
- **A migration step trusting LLM routines that ran before**: no version it would run for lacks `trust.json`, and it would still trust what I may never have reviewed

## Decision: compatibility with earlier records lives in migrations
Run history read records "from before" in `history.ReadBrief` (an ID from the path, an occurrence from events or times, an outcome from a former `error`, an occurrence written with an offset), notifications read `acknowledge` as `run` and dropped the retired kind on every load, trust records kept their former `consents`/`permissions`/`holds` keys forever, and remote sync asked `automations list` for `kind: all`. Now migration steps complete history records (`id`, `occurrence`, `outcome`; `error` and `kind` dropped), turn a notification's `kind` into its one classification, `source` (system or run; `Source()` derived it before), and strip the former trust keys; reading takes what's there. A run's notification is validated where it comes in (a plugin's `notify_me`, a program's `$PA_NOTIFY`), not by kind when it's stored. The serve protocol was 3 for that release (4 since the automations tree: `automations list` replaced `routines list` and `hooks list`): a core or relay of an earlier one refuses another clearly.

### Rejected
- **Leaving the trust records' former keys, ignored**: they stayed in the file forever, and a test pinned reading them

## Decision: `PA_*` stays as programs' environment
Programs and streams are told about their run in `PA_TRIGGER`, `PA_FOR`, `PA_RUN_ID`, `PA_RESULT`, `PA_NOTIFY`, `PA_CURSOR` and `PA_STREAM` (`PA` was the product's first name, Process Automator), and a prompt gets `{{trigger}}`, though the JSON calls the same thing `origin`. They're the interface of executables and prompts people wrote, which no migration can rewrite in a program, so they keep their names.

### Rejected
- **Renaming them to the current names**: every program written against them would break silently, reading an empty variable

## Decision: a plugin declares one list of dependencies
Since replaced, for plugins, by "a plugin is a section of the config file; none is defined in code": a plugin's dependencies are its permissions and its sign-in; the list stays for programs and streams (`programs.Dependency`).

The engine reads what anything depends on as one list of rows, but `pluginapi.Plugin` declared two (`Permissions`, names, and `Apps`, each `{Name, Off, Tools}`), and a program's file was read into two again (`Program.Permissions`, `Program.Apps` of a third app type), so the plugin's rows, the routine's tool-conditional apps and a program's rows were each built by a loop per list. Now a plugin's `Dependencies` is one list of `pluginapi.Dependency`, made with `pluginapi.App(name)` (`.Off()` to hold it closed) or `pluginapi.Permission(name)`, either `.ForTools(…)`; a program's `needs`, `holds` and `permissions` keys are read into the same list at parse time, and a config server's `permissions` key into its plugin's; the engine turns any such list into rows in one loop (`declared`), filtered by tools for a routine. The file keys stay, so nothing written needs migrating; a compiled-in plugin changes its declaration.

### Rejected
- **An interface per kind of dependency in `pluginapi`**: the engine would switch on the concrete type all the same, behind more API
- **A permission with `.Off()`**: refused when the plugin is validated, as the walk refuses anything but an app off

Since replaced, for the plugins a plugin uses, by "a view's dependencies are one list of rows, and each thing answers for itself": `InProcess.Uses` is gone; a plugin names one it uses with `pluginapi.Server(name)` in the same list, and an in-process plugin whose list depends on its settings gives it from `InProcess.Dependencies(host)`, added to `Dependencies` when the app loads.

## Decision: a view's dependencies are one list of rows, and each thing answers for itself
The engine read what anything depends on as one list of rows, but output split it again: a view's `DependenciesView` had `permissions`, `apps` and `signIns`, each with its own filter (a sign-in only while missing) and sort (only permissions), with no row for a stream or a plugin; the routine's stream came back as `stream`, its plugins as `servers`, the review's "trusts too" as `also` strings and as `trustedToo` on an app's or a stream's own view, beside `off` and `by`, which meant nothing in `apps list`. What depends on a thing was `neededBy` on an app (hiding what holds it) and a permission, `routines` on a stream, and setup rebuilt "used by" itself. Every reader, in Go and in each frontend, took the lists apart by category. Now a routine's, a stream's and a plugin's view has one list, `dependencies`, of `DependencyRow`: the thing's `name`, what it's `called` (app, permission, sign-in, stream, plugin), what declares it (`by`), whether it's needed `off`, whether trusting the dependent trusts it too (`trustedToo`), and the thing's own view in the one field of its kind (`app`, `permission`, `signIn`, `stream`, `plugin`). The list is every row the walk reaches, in the walk's order, none left out (a sign-in says whether it's `signedIn`). In a row, a view leaves out its `dependents`, and a stream's or a plugin's its own `dependencies`, which are rows of the same list. Every thing's view has `dependents` (`{name, off}`), from one index of every installation's walk, built once per listing.

Each dependency answers what readers asked its type: the outcome a run that tries anyway ends with (a sign-in `needs-reauth`, an app `failed`; none for a permission, a stream or a plugin, which keep it from running), carried on its problem (`Problem.Outcome`); whether it's untrusted; its row's view; and its setup step (a sign-in's, an app's, and a permission's, `Allow <label>`, with its request command where the OS can be asked; a routine's problem about a thing with a step of its own isn't a second step). A permission's fix is that command, so doctor and the review say it without a pane lookup. Only an app is ever off: the declarations refuse anything else (`pluginapi` validation, and only `holds` holds), so the walk doesn't. The health reset records unmet things by name, not Go type (a migration rewrites the earlier record). The walk still asks whether a thing is a dependent (its rows are walked in turn) and whether it resolves itself (`Resolvable`).

A plugin's list is its config entry's `permissions` (since "a plugin is a section of the config file; none is defined in code"). A program's and a stream's file embed one `programs.File` (its `Declared` keys `permissions`, `needs`, `holds` read into rows at parse time) and one field table; a stream refuses `holds`. A name is valid by one rule (`names.Valid`). A plugin's kind and endpoint are worked out once (`PluginViewOf`), and `plugins add|remove|check` embed its view. The contracts' generator keeps a root type in `$defs` when it contains itself (a stream's view in a row of a stream's view). The views' types, the rows, actions and the setup step are one leaf concept (`views.go`): the vocabulary a dependency answers in, which the walk, setup and every thing share; each `View` stays beside its thing.

### Rejected
- **A `Displayable` interface returning `any`** (still rejected): the contracts are generated from the concrete types; a row with one optional field per kind is the same union, typed
- **Views grouped by type** (the earlier choice): each category had its own filter and sort, streams and plugins had no row, and every reader rebuilt the list from the parts
- **A thing's own dependencies nested in its row**: the walk already lists them, by it, and plugins using each other would recurse
- **The dependents index kept on the app once built**: an app that outlives a change to what's installed (the daemon's between passes, a test's) read it stale; listings build it once instead
- **One `Stream` type holding its parsed file**: a dependency is a comparable key of the walk and of the dependents index, and a routine names a stream that may not load; the stream stays a name, its installation a separate value, as an app's is

Since "each kind of thing is an object, and unmet is a problem that blocks", a dependency is the object itself, compared by its key, and a stream that doesn't load is its object with no definition; the installation stays a separate value, read by the store.
- **The config entry's permissions added to a preset's**: replacing the preset's server and keeping its apps would join two servers' needs; the entry replaces the list as it replaces the server

Since replaced, for a config entry that overrides a built-in server, by "one description per thing": the entry's permissions are added to the preset's list, so the preset's apps stay.

## Decision: one description per thing
A routine was described twice, its view and its run-status entry, the view copying the entry's last run, health, summary, running, gaps and catch-up, a remote's view copying them again from its status, and each phrasing "what's wrong" its own way: the view joined its problems without its trust, the entry joined them with its trust and split its stream's off into a second string, which run status joined back ("its stream " + …). Now the run-status entry (`runstatus.Routine`) is the routine's standing, made by its trigger from its readiness, and the view embeds it: the same `problems`, each a value (`text`, `fix`, `untrusted` for its own trust, `stream` for one about the stream it listens to, which run status gives one reason per stream), merged with what run status keeps (last run, gaps, catch-up, the health reset) by one function (`Routine.After`), which the daemon's sync uses too. A remote's row takes its entry from the remote's status in one assignment.

The same goes for the other things described more than once:
- A run is one head (`runstatus.Run`: ID, routine, origin, occurrence, session, backend, folder, times, outcome, reason) that a history record, a listing's row and run status's last run embed; a listing's row adds what it counts.
- A sign-in is its view (`SignInView`: signed in, the problem that keeps that from being told, the plugin an account is of, its fix, what needs it), which `auth status` lists; whether it's signed in has one rule (`signin.Set.State`), which its unmet problem reads too; a plugin's sign-in is built by the sign-ins (`signin.OfPlugins`), not a switch in the engine.
- A plugin's account says which plugin it's an account of on its own entry (`plugins.Plugin.AccountOf`), not a side map.
- A tool is one shape (`mcp.Tool`, made from an MCP tool by `mcp.ToolOf`): `mcp tools` lists it, a plugin's trial keeps it, a routine's checked allowlist carries it with its server; `readOnly` is absent when the tool declares no annotation, and `Reads()` says whether it runs in a dry run.
- "What's wrong" is one value (`runstatus.Problem`; `runstatus.Reason` since "a problem has one shape, and every view carries its problems"): a doctor finding embeds it with its area and subject; a remote's findings are findings, its own doctor's decoded as they are; `automations check` returns routines' views, whose problems are those of run status (one that's only its own trust doesn't fail the check).
- A remote is one view (`runstatus.Remote`: how it's reached, its version, state, since, problem, and what its status says), for `remotes list`, `remotes check` and run status's remotes alike, and it says what's wrong with it and the fix (`Remote.Down`), which run status's reason and doctor read; the CLI qualifies a remote's rows from its cache (`RemoteCache`) as it is.
- Turning a routine on is one value its trigger makes (`TurnOn`): the setup step, whether turning on resumes it, what resuming does and what's said after; the trust review holds it.
- A config entry for a built-in server replaces the preset's server and adds its `permissions` to the preset's dependencies, so the preset's apps stay (an entry that drops the preset's apps would silently stop opening them).

### Rejected
- **The view built from run status alone**: run status is the daemon's last pass; a view built after a change (resumed, trusted) must say so at once, so the view makes the standing fresh and takes only what run status keeps
- **A routine's own trust left out of its problems**: the entry and the view would again disagree on what's wrong; it's there, marked, so a check can tell it apart without a second field
- **The stream's problems kept on a stream's own entry in run status**: every routine on the stream reads its stream's problem to know its own health; one value per problem, saying the stream it's about, is grouped once into the stream's reason

## Decision: one trust review, over any installation
Whether an installation is trusted was phrased in five places with three formats (a routine's, a stream's, an app's scripts'), a stream's view switched on the review itself and kept a load error in `untrusted`, an app's and a stream's "isn't installed, doesn't load, isn't trusted" were two copies, and `apps trust`, `streams trust` and `automations trust` were three flows, the routine's loading trust three times. Now `Review` (loaded once, its approval once) says why it isn't trusted in one phrasing (`not trusted yet`, `changed since you trusted it (…)`); said of the thing itself it adds the command, said as a dependency it's "isn't trusted (…)". Whether a thing is installed or loads is its store's answer (`App.loaded`, with the store's install fix: a shipped template, else `add --from`). A stream's view has `problem` and `fix` for those, as an app's has; an app's view always shows its scripts' checksums and changes. `ReviewTrust` takes any installation: it reviews it and what it depends on that isn't trusted, reading trust once, and holds the turn-on value; one CLI flow (`trustFlow`) asks and trusts for all three commands, each giving its own view and description. Readiness is problems only: a broken config is its one problem, and its own trust is kept apart (`self`) from its other problems so setup and checks can leave it to turning on.

### Rejected
- **A trust view per kind** (an app's review view with checksums): the view of the thing already has what the review shows

## Decision: a template brings templates, in one list
A template's dependencies were two fields (`stream`, `apps`) with two side maps in the engine (`withStream`, `comesWithHook`) and two outputs (`withStream`, `withApps`). Now a template says what it brings as kind and name when its store reads it, resolved against the catalogue into one `with` list of template IDs; `templates list` gives each brought template's own row in `with`. What differs between a brought stream and a brought app is the brought template's store's answer (`Form.Required`): a required one (a stream) is one choice with what brings it, not listed on its own, its parameters merged while it isn't installed, a missing or ambiguous template an error, and it gates the platforms; an optional one (an app) is listed on its own too and brought only where it runs. The template file keys don't change.

### Rejected
- **Template IDs in the template's own files**: the routine's file already names its stream, and a program's its apps

## Decision: a stream stays two types
Retried with the dependency keyed by name and the parsed file behind a pointer: the walk and the dependents index key on the dependency, a pointer differs per load, and a routine names a stream that may not load. The reason under "a view's dependencies are one list of rows" holds.


## Decision: the core gives its words and targets
Each frontend re-decided what the core already knew: where a status reason leads (a precedence switch over `failed`, `acknowledge`, `setup`, `gaps`, `stream`, `routine`, in three orders), a permission's state words and whether it blocks (copied line for line into the tray and Swift), a trigger's, a stream's and a gap's words, the actions' labels and whether turning on needs a review first, an outcome's colour (three tables that disagreed), setup's groups and the commands a step runs (shell lines parsed back). Now the core says them and frontends map them one to one:
- Where something leads is a `Target` (`action`: open-url, show-run, show-stream, show-updates, show-setup, show-notifications, show-remotes, show-app; with what it's about), worked out by one function (`Target.Aimed`) when a notification is made or a reason assessed; a notification stores it (`update`/`setup`/`gaps` flags gone, a migration rewrites the earlier ones), a click returns it, a reason carries it with its `health`.
- An outcome says its health and its words (`Outcome.Health`, `Said`, `Started`); records and run status's last run carry `health`, so a frontend maps health to a colour and nothing else. Doctor's last-run finding, run status's reason and the pipeline ask it.
- A permission's view carries `blocks`, `shown` and `stateText` (`permissions.Status` answers them); a request carries `instructions`; a view with dependencies carries `wontRun`.
- Views carry their words: a routine's `when`, `eachRunText`, `rateText`; a gap count's `gapsText` (with the cap); a catch-up's `text`; a program's `writesText`; a stream's `modeText`, `summary`, `health` and its hint as a sentence; an app's `runningText`; update progress's `text`; a usage report's `title`, its windows' `label` and `text`, and its `notes`.
- An action carries its `label`, a `confirm` (delete), and `review` when taking it trusts something unseen (turn-on of an untrusted routine or stream: "Trust and Turn On…"); `stop` is offered only while a run goes, waits or catches up; a prompt has `memories`, a stream `edit`.
- Setup's steps carry `actions` (argv, labelled) beside the agent's shell lines, and a `group`; the output lists the groups with their progress. The interactive setup runs the actions.
- A backend gives its usage meter (plan, budget or none, `usage.Meter`), so `App.Usage` doesn't dispatch, and a budget counts the runs of the backend in use, by its name.
- Capitalising and "a, b and c" are one helper each (`internal/words`).

### Rejected
- **Words in the frontends, enums in the core**: three copies that drift, as the outcome colours did
- **Setup's commands as argv only**: an agent setting up with me needs the placeholders and the notes; the shell lines stay for it, the actions for what runs without asking me anything

## Decision: a hook in code, routines and hooks for people
Since replaced, for what people see, by "one automations list, tree and folder": the engine and the edge layer stay as below; the two trees, the two MCP tool sets and the two stores went.

Since replaced, for the name in code, by "a hook is a trigger, an action and its last run; what I install is an automation that owns one": the runnable is `engine.Automation`, and its hook is only its trigger, its action and its last run.

A routine is a hook whose trigger is the clock; the code says so. The engine, the store's model, trust, the daemon, readiness and run status know one runnable, `engine.Hook` (`HookView` in the contract), with a trigger (the clock or a stream's events) and an action (a prompt or a program). "Routine" and "hook" are two words people use for it, and one layer gives them, the edge (see [[#Decision: the edge layer]]): `edge/store` reads the files (a routine file's implicit clock trigger, the folders and file names), `edge/views` gives each view its `section` words, a notification's `icon` and the words frontends show (labels, headlines, tooltips, file titles, setup group titles, the per-section words in `paths`), and `edge/store` names where each one's settings, data and secrets are kept (see [[#Decision: an automation keeps 6.6.0's setting, data and secret names, chosen by its on]]). The CLI is part of that layer for its own text: its `routines` and `hooks` trees are one set of commands built per store (`group`), and they get the store's choice, trigger and words from the edge; it decides none of them. What people see is 6.6.0's: two trees, `start`, `run` and `automations fire`, the `hooks` guide topic, and 6.6.0's MCP tools (Claude may create routines, never adds or trusts hooks or streams). Frontends read `section`, `icon` and the words; they never derive them from `on` or a kind. The two words themselves are constants in one leaf package, `core/internal/edge` (it imports nothing of ours); the rest of the core returns what it would say as a value the edge words (see [[#Decision: the edge layer]]), so a grep for the words outside the edge and the migrations finds only Go names of the hook-only model and fixed JSON, enum and record-key names. The hooks tree's help is the routines tree's, reworded by those constants.

### Rejected
- **"Routine" as the umbrella name in code** (as #129 had it): it turned the runnable into the scheduled case, and every hook read as a routine with an exception
- **One `routines` tree for both, as #128 and #129 had**: a user-facing change nobody asked for; the split is the users' vocabulary, kept at the edge
- **Frontends choosing the section by `on`**: the same rule in four apps, and a classifier the core already knows

## Decision: two stores, each with its prompts and its programs
Since replaced by "one automations list, tree and folder".

Routines live in `routines/` and hooks in `hooks/`; each has `prompts/<name>.prompt` (partials, `_x.prompt`, in `automations/prompts/`) and `programs/<name>/routine.yaml` or `hook.yaml` beside the executable, so YAML and Dotprompt files never share a folder. A store parses its files into a `Hook` and refuses one of the other kind (`on` in a routine's file, none in a hook's). Names are unique across both stores: a duplicate is refused when added, created or installed, and one left on disk is a problem of both until one goes. Data folders, settings and secrets keep 6.6.0's names (`program-data/`, `hook-data/`; `routines.<n>.` and `hooks.<n>.`; `program/<n>/` and `hook/<n>/`), so the one migration step (`storeFolders`) only moves files: 6.6.0's `routines/<n>.prompt`, `programs/<n>/program.yaml` and `hooks/<n>/hook.yaml|hook.prompt` go into this layout, and an unedited template install keeps matching its template. No secret moves, so a failed move can't sign anything out. A template's files say its kind: `routine.yaml` or `program.yaml` is a routine program, `hook.yaml` a hook program, `hook.prompt` a hook prompt and a bare `.prompt` a routine prompt.

### Rejected
- **One folder per runnable, every file named for the umbrella** (#129's `routines/<n>/routine.prompt`): it moved everything a 6.6.0 install had, its secrets included, for a name nobody sees
- **One data and secret prefix for both stores**: simpler to say, but it moves every program's data and secrets for no one's benefit

## Decision: a migration stops at its first failure, and a process tries once
Since replaced by "a migration leaves what it can't convert as it was".

The steps run in order and the count is written up to the first one that fails, so a later step never runs on what an earlier one left half done, and a retry starts at the failed step. A load tries the chain once per process for a data folder: after a failure it doesn't try again under the exclusive lock on every command, and `doctor` (area `data`) and setup (a `data` step) say what failed until a new process succeeds.

### Rejected
- **Running every pending step and joining the errors** (as it was): a step that depends on an earlier one ran anyway, and a failure retried every step on every command

## Decision: a review shows everything its yes trusts
Trusting a stream also trusts the apps it needs that aren't trusted, so its review shows them as `trustedToo` rows with their scripts and checksums, and the stream isn't `trusted` while one of them isn't (since "a problem has one shape, and every view carries its problems", its `problems` name it). Setup's app step offers its review (`apps trust <app> --check`) and marks its trust action `review: true`; the interactive setup runs the trust without `--yes`, so it shows the review and asks. A view offers a run only when it would run: a real one while the runnable is trusted, a dry run too while a program's dry runs need trust.

### Rejected
- **Trusting what a stream needs without listing it**: a yes that trusts more than it showed

## Decision: a broken template is skipped and said
One template that doesn't load is left out of `templates list` and `templates outdated`, with a warning naming it, instead of failing both. A folder template is compared with what's installed under the store's own file name, so a `program.yaml` template still matches the `routine.yaml` it installed.

### Rejected
- **Failing the whole catalogue**: one bad template hid every other

## Decision: trust.json keeps 6.6.0's shape
`trust.json` keeps its records under `routines`, so a 6.6.0 process still running during an update (a CLI holding a lock, `mcp serve`) still finds what is trusted instead of reopening nothing. The key is a stored name, not a word in the code: the store's field is `Installations`. A rewritten record drops 6.6.0's `consents` and `watcher` duplicates: 6.6.0 reads a record without `consents` as unrecorded and leaves consents out of its comparison (`Record.Approves`), and fills `stream` from `watcher` only when `stream` is missing, so it still finds the record trusted. Likewise `template-installs.json` loses `kind`: 6.6.0 only skips such a record in `templates outdated`.

### Rejected
- **Renaming the key to `installations` by a migration** (as before this release): every 6.6.0 process alive during the update saw nothing trusted

Since replaced by "state lives on the objects, and one file is their saved copy": trust records moved to `state.json`, so a 6.6.0 process still running during an update finds nothing trusted until it exits.


## Decision: one automations list, tree and folder
Everything that runs is one list for people too: the apps show one Automations list (and one sidebar or menu entry), the CLI has one tree, `automations …` (create, list, show, update, delete, check, trust, pause, resume, fire, logs, report, catch-up, backfill, dismiss), the MCP server `automations_*` tools, and the store one folder, `automations/`, flat: `prompts/<name>.prompt` and `programs/<name>/automation.yaml`. A routine and a hook differ only in how they're shown: the edge layer gives each entry its `section`, `sectionTitle`, `noun` and `icon`, and each view its `facts` (a routine's schedule and next run, a hook's events and its stream's last event), `tag`, `triggerTitle`, notes and sentences, so the apps render fields and never branch on `section`. The file decides which one it is: `on` makes a hook, anything else (a `schedule`, or none: by hand) a routine, read by the store's interpretation layer (`edge/store`) into one store, each file keeping 6.6.0's settings, data and secret names for its kind. `automations create` reads the file (`--kind` only checks it). Claude still never adds a hook: one on events is refused as `--source` text (`ErrOnEventsFromAFile`), so only a terminal adds one, from its file.

### Rejected
- **Two trees and two lists, as 6.6.0 had**: the owner's choice is one list; the two words stay for display
- **`routines/` and `hooks/` under `automations/`**: a split by what a file says, kept in its path too; a file that changes from one to the other would have to move

## Decision: the former names stay as aliases
`routines …` and `hooks …` are hidden trees of the same commands as `automations …`, each keeping 6.6.0's behaviour by showing and taking only its own kind (`routines list` lists routines, `hooks show <a routine>` refuses it), and `watchers …` is an alias of `streams …`, so old scripts, setups and docs keep working; a remote is asked by the one name (`automations …`), and the old relay links (`/cores/<c>/routines/<x>`, `/hooks/<x>`) redirect to `/automations/<x>`; `guide routines` is `guide automations`, and `guide streams` `guide hooks`. The former names live in the CLI's part of the edge (`cli/group.go`). `run`, `start` and `stop` keep their `<routine>` argument. The MCP server no longer serves 6.6.0's tool names: since "Claude gets the commands I use most as tools, and the CLI in its shell for the rest", it serves only `automations_*` among them.

### Rejected
- **Dropping the former names**: every script would break on update

## Decision: a migration leaves what it can't convert as it was
A step that can't convert one item (an app whose running script's name is taken, an automation whose new place is taken, a record that can't be rewritten) leaves that item as it was, says so in `doctor` and setup, and completes; the rest are converted, and the step runs again on every load until nothing is left (`<data>/migration-left.json`). Only a step that can't run at all stops the chain, as before. A process retries a failed chain after five minutes, so the daemon, which reloads the app every pass, recovers without a restart.

### Rejected
- **Stopping at the first failure** (as the release fix had it): one app's taken script name left every program and hook unmoved, and the app list showed nothing
- **Telling 6.6.0's hook folders from an unreleased four-folder layout (`hooks/prompts`, `hooks/programs`) in the migration**: the layout never shipped, the rule needed the migration counter, and the counter moves after a first run, so a 6.6.0 hook named `prompts` left by a conflict was taken for that layout on the retry; whatever such a setup left is reported, to move by hand


## Decision: an app load reads each store once
An `App` the daemon loads reads the settings once, as it's loaded, and finds what's installed on the objects its load handed each store's reading to; any other `App` reads them when asked. Readiness asked for the same app's state from every dependent, and each ask parsed every `app.yaml` and checked every name against the other stores. The two kinds of automation share one folder, so a name can't clash between them and isn't checked.

### Rejected
- **A cache keyed by file times**: a second notion of freshness for what one pass reads anyway

## Decision: 6.6.0's words where the apps show them
The core gives the apps 6.6.0's words for what they show: the usage card (`title`, each window's `label`, `text` and `caption`, `notes`, `titleInBody`), setup's buttons ("Set Up", "Enter API Key…", "Sign In…", the Open button's help, the app trust's "Trust" after its review), the two delete confirmations (a prompt's, a program's) and a stream's, relative dates as 6.6.0's apps formatted them ("Today at 09:20", "Tomorrow at 09:20", "2 Jan 2006 at 09:20"), a remote's state line ("connected · 6.6.0 · since …"), the read-only note under a file, and the sample event to fire with. The CLI prints its own 6.6.0 text (`usage`, `runs`' TRIGGER, `apps list`'s NEEDED BY and true/false, `auth status`'s kind column, `check`'s "(program)").

### Rejected
- **Each app formatting dates and building sentences**: the same words in three apps, drifting apart

## Decision: an older process after an update
The installer stops and restarts the daemon and the frontends. An `mcp serve` started before the update keeps running: it only relays its client to the daemon, which the update restarts, so the client gets the new version's tools. Nothing kills it: it's the user's Claude session. Going back to a version before the automations folder needs the data folder restored.

### Rejected
- **Stopping every `mcp serve` the updater finds**: it would cut off a session mid-task, and the new binary already answers it

## Decision: an automation keeps 6.6.0's setting, data and secret names, chosen by its on
The core keeps one store of automations, but 6.6.0 kept a routine's settings under `routines.<name>.*`, its data in `program-data/<name>` and its secrets as `program/<name>/…`, and a hook's under `hooks.<name>.*`, `hook-data/<name>` and `hook/<name>/…`. Those names stay, so an upgrade keeps everything. They're fixed constants of `edge/store` (`store.Scheduled`, `store.OnEvents`: `hooks.Stored`, a section, a data folder and a secret prefix), never derived from the words people see, and the file picks one: with `on` it's kept as a hook was, otherwise as a routine was (a file that doesn't load, as a routine). The loader puts it on each `hooks.Hook` (and on each file that doesn't load), and the engine keys settings, data and secrets from it; the section it holds is also what run status, notifications and the hidden `routines`/`hooks` trees go by. Adding or removing `on` therefore moves where its settings, data and secrets are read from: `automations update` and `automations check` warn when the other names still hold some, and nothing is moved or deleted. An update that does it leaves the automation paused under its new names, as a new one starts, so trusting it doesn't also turn it on. A run's failures that name what ran (no outcome, a folder missing, …) carry its section, so they say "hook" and give `hooks.<name>.folder` for a hook.

### Rejected
- **Keeping the names an automation was first seen with**: one more record per automation, read on every load, to spare a warning on a rare edit
- **Refusing an update that adds or removes `on`**: it's a legitimate change, made in a terminal, and trust already asks for a new review
- **Prefixes built from the display words**: rewording the edge would orphan every setting

## Decision: the edge layer
What the UX needs but the app's logic doesn't lives in one layer, the edge (`core/internal/edge/…`): everything that talks to the outside. It's a few packages, each one sentence:
- **`edge`**: the words people see ("routine", "hook", "automation" and their forms) and the rules that pick one, such as a notification's icon
- **`edge/store`**: the files I write, read and written back: automations (prompts and programs, the schedule shorthand, `on`, old file names, the folder layout), streams, apps and plugin folders (`plugin.yaml`)
- **`edge/views`**: every shape the CLI, the MCP server and the apps read (`HookView`, `StreamView`, `AppView`, the dependency, permission, sign-in and plugin views, actions, setup, sections, templates, updates, status entries and targets), built from the engine's data-only facts (`engine/facts.go`), with their words, and the holes in the core's sentences filled (`said.go`: an automation's noun, a command, a schedule in words)
- **`edge/schedule`**: a schedule in words, and the picker `schedule build` and `describe` read (the engine keeps the cron expression; a view says it)
- **`edge/wire`**: connects the edge to the core once at startup (`wire.Connect()`, from the CLI's wiring and `enginetest`)

The rest of the core is logic and never imports the edge; Go's imports and `make coupling` show it. The engine's own records (run status, history, trust, settings, notifications) stay in the core; migrations stay in `migrate*` and may use the edge's parsers. The CLI's part of the edge is `cli/group.go` (the tree's name, the former names and their topic aliases).

The engine reads its stores again on its own (lookups by name, readiness, the daemon's passes), so the CLI can't hand it finished values. Instead the core takes, once, how to read each kind of file and nothing more (`userfiles.Readers`, a leaf package: per kind, load its folder, read one from a template's text, and the names a description file of that kind may have; a plugin folder's manifest), from `engine.UseReaders(store.Readers())`, the one call `wire.Connect()` and the engine's tests make. It never writes a user's file on its own: whatever writes one (create, update, delete, a template's install or update) takes `userfiles.Writers` from its caller, the CLI, which passes `store.Writers()`. The one write the core does itself is a shipped app installed when a run needs it, which is the core's own template copied whole into the apps folder.

Since "a file is read raw through one cache, which keeps what is parsed from it until it changes", there are no readers to take: an automation's file is parsed by `automations`, beside its type, and read through the app's cache, as a stream's and an app's are. The words an error from it needs, an automation's noun and a hook's, are `said` holes the edge fills. Writing stays the CLI's, through `userfiles.Writers`.

Since "each kind writes its own files", `edge/store` and `userfiles` are gone, and the edge holds no file. `automations`, `streams` and `apps` each write their own beside their parser: `Stage` copies a folder's executables beside where it goes, `Write` writes the definition's text (the text a person wrote, kept as it was parsed) and moves the staged folder into place, and `Delete` removes it. The engine calls them, so a shipped app is written as any other app is, not copied whole. "Writers injected once like the readers" is moot: there is nothing to inject.

The core writes plain English for everything that reads the same whatever an automation is shown as (I/O and parse errors, update steps, backend hints, run status), and leaves holes only where the outside decides the words: a `said.Text` (the leaf package `core/internal/said`) is text with typed holes, of four kinds: an automation's noun by its section (`said.NounOf`), a command (`said.Cmd`: what it acts on and its arguments; the edge gives the program's name, the tree and a file's name), a schedule (`said.ScheduleOf`, said in words) and nothing else. `said.T`, `said.F` (a format whose arguments may be holes) and `said.Errorf` build one; a `said.Error` is an error carrying one. `edge/views.Say` fills the holes, and `wire.Connect()` hands it to `said` once (`said.UseWords`), so a `said.Text` printed, logged or stored anywhere (its `String`, an error's message, a log line) reads in words. Whatever the core keeps (run status, history, notifications, a stream's failure, a failed reopen) is therefore written as text at the point it's written, never with a hole left in it; the `*Says` fields stay only for values handed to `views` before they're shown. Without the edge connected (the core's own package tests) a hole prints as `{…}`. Settings' and prompt fields' descriptions are the core's plain text, which `views.Describe` rewords where it names a kind. A few names stay in the core as wire values, not words: a template's `kind` (`routine`, `program`, `hook`, `stream`, `app`), `hooks.On`'s own sentence ("When End key pressed (from keys)"), and the command a daemon asks a remote for its rows with (`automations list`, part of the serve protocol); changing any of them breaks a client, so they're kept as values are.

### Rejected
- **"Vocabulary" as its name**: it holds rules and display fields, not only words, and the name hid that it's the edge between the hook-only logic and what people see
- **One `edge` package**: it would mix file parsing, view shapes and words; each sub-package says in a sentence what it's for, and only `edge/wire` knows the engine and the edge together
- **Finished values handed down from the CLI**: the engine reloads its stores itself in too many places (lookups, readiness, daemon passes); one injected reader per kind of file covers them all
- **A folder interface per kind injected into the engine** (parse, path, exists, write, add, delete): the engine reached the CLI's writes through it, and every caller of `Exists` or `Path` asked the files again; readers alone, with existence, paths and hashes taken from what they load, are shorter to explain, and the daemon can't write
- **Writers injected once like the readers**: then nothing would show which commands change a user's files
- **Neutral wording in the core instead of the edge's words**: the apps and the CLI must read as before
- **Placeholders in the core's text, filled through a global the edge sets** (`words.Fill`, `{ClockNoun}`): the core still wrote the sentences, any entry point or test that skipped the setup showed `{ClockNoun}`, and the fill was one more mutable global; values the edge words need neither
- **Words handed to the engine and memory at startup** (`engine.UseWords`, `memory.UseWords`, `notifications.IconOf`): the same global by another name; the edge words what they return instead
- **Every sentence as a kind the edge registers words for** (`said.So("kind", args…)`, 181 sayings): most never depended on routine or hook, the kinds were strings a typo broke silently, and a test parsing the source stood in for the compiler; plain English with four typed holes says the same in far less

## Decision: Claude adds any automation; trust is the gate
Over MCP, Claude adds and updates any automation: a prompt on a schedule, by hand or on a stream's events, and a program from its description file's path. Trust is the gate, not adding: whatever is added or changed starts paused and untrusted, a program's copy doesn't run until it's trusted (dry runs included), and a hook acts on a stream's events only once trusted, after a review that says what it can do. Keeping adding to a terminal made Claude hand me files to add that I'd review the same way when trusting. Trusting, and adding streams and apps, are commands rather than tools: Claude runs them only when I ask (see "Claude gets the commands I use most as tools, and the CLI in its shell for the rest"). Streams and apps are code of their own the automations lean on, not automations.

### Rejected
- **Only prompts on a schedule or by hand from Claude**: the review at trust already covers programs and hooks, so the rule only cost a round trip through the terminal
- **Streams and apps as tools**: a stream's watcher and an app's scripts run outside any automation's review, so they're added only when I ask

## Decision: a problem lives on the broken thing, and status is a tree over the facts
Setup, doctor, status and health each worked out "what's wrong" with their own problem type and kinds, and hand-written rules kept one fact from being reported twice. Now there's one blueprint (`problem.Problem`): `On` (the thing that's broken, or none for the app itself), `What` (one value, naming its thing: "the app mail isn't installed"), `Fix`, `Severity` (`error` or `attention`) and `Setup` (a one-time step only I can take: sign in, allow a permission, choose a backend, trust something). There's no kind: a field is allowed only if every consumer can handle it without knowing which problem it's looking at. Each thing produces its own: a dependency's `Unmet` (what keeps a run from using it) and `problems` (what else is wrong with it: a stream failing or waiting for its app, an app's failed reopen), a hook its own (its trust, its action's, its trigger's, a prompt with no declared outcome as `attention`), and the app its own (the daemon, the backend, the data folder, secrets, the usage limit, notifications waiting, no automations yet).

Everything is a problem: if something shows in `doctor` or setup but not in health, that's a bug. A paused stream is a problem of every automation that listens to it, since an automation depends on its stream.

The tree is worked out by one function, `App.Tree`, over the facts as they are, history included: each thing's node holds its problems and, below it, the nodes of what it needs (behind a thing that's unmet, nothing more is asked); an automation's node adds what its runs say (a failed, stuck or missed run, gaps), and the top holds the app's own problems, the automations that are on (a paused one passes nothing up), apps whose reopen failed and the remotes' own reasons. A node's status is its worst severity, and walking down lists each thing's problems once, however many paths reach it. Nothing is stored or cleared: a problem ends when the facts change.

"Can it run?" stays the daemon's question, answered by `Readiness` from a hook's branch of the tree: its problems are the branch's errors, and what stops a run is its own errors, anything untrusted it reaches, and what's unmet on a thing a run can't get past (a sign-in ends the run `needs-reauth` and an app `failed` instead, which stays the thing's answer, not the problem's). A stream failing or waiting for its app no longer keeps its hooks from listening: it's what happened to the stream, and they hear it again the moment it's back. Trust is the thing's answer too: what a view calls untrusted is read from the things, not kept as flags on readiness. Readiness holds one list, the branch's problems as the walk finds them: its errors are what `Problems` and the entry show, its `attention` ones the warnings, and health and summary come from what the node passes up, so a schedule that doesn't parse is the automation's own problem, in the tree as in its entry. What stops a run is split once, into untrusted and blocked, and turning on, the clock and the actions read those two. A file that doesn't load is an automation node whose one problem says so, not a node of a kind of its own, and status lists the automations the daemon holds.

### Rejected
- **A kind or type on a problem**: each consumer branches on it, which is the five parallel models again
- **A problem carrying the paths that reached it (`By`) and spoken from them**: one fact said differently per path, with grammar to join them ("need" or "needs"); the tree shows the path, and the problem says only its thing
- **Storing problems and clearing them on a fix**: a missed clear leaves a stale problem, and history already says when one ended
- **"Blocking" as a field on a problem**: whether a run can still try is the daemon's question about the thing, not part of what's wrong
- **"Condition" as the name**: it reads as a dependency, or as a Shortcuts condition that gates a task, and it's too vague to say what's meant. What's meant is something that compromises the app's health: a problem
- **`Kind` for error or attention**: `Severity` says what it measures
- **A paused stream as nothing, like a paused automation**: an automation depends on its stream, so it can't run, and saying nothing would hide that

Since replaced, for how the tree is built, by "every node holds its definition and its state, and the walk judges": `App.Tree`, `problem.Node` and the grower's second pass over the edges went. Since "a stream I pause is off, and what hears it is red", a paused stream is a state the stream offers, not its problem, and what hears it has an error of its own. Since "a stream I pause is red, and what hears it is red from below", the pause is the stream's problem again, and nothing is held for it. Since replaced, for an empty app, by "an app with no automations is grey, and isn't a problem". Since "each kind of thing is an object, and unmet is a problem that blocks", whether a problem blocks is a field after all (`Blocks`), since unmet was never just "has an error".

## Decision: health is one rule over one walk, and each node says what it passes up
Health was worked out by five rules: one for a node, one for a routine's entry, one for the app, the paused automations filtered twice beside the tree (they hung on a list of their own, outside `Below`), and a remote that carried its own health and reasons copied from the status it published. Walks were written four times. Now every automation is below the app, and there's one walk (`walk`), whose visitor says whether to go further down. A node that passes up less than it holds says so (`passing`): an automation that's on passes everything, one the app paused past its rate passes its own problems, one never started passes only its own setup problems, and one I paused passes nothing; none that isn't on passes what's below it. A head shows its whole branch whatever it passes up itself (`status <name>`), down to what's unmet: there, the unmet thing is the reason and nothing below it is asked, at the head as anywhere; and a routine's entry shows what it passes up, `Paused` while I've turned it off. Health is one rule over reasons (`runstatus.HealthOf`), for a node, an entry and the app alike: the worst reason, else `ok` while it's on, else `none`. A remote's node reads the status it follows, so `runstatus.Remote` has no health of its own. Each node has its key (`Key`), so nothing switches on a node's type to name it.

A stream's view still worked out its health with a switch of its own over its facts, so an untrusted stream was `attention` in its list while the hooks on it were `error`, and one whose app wasn't running was `ok`; an app's view worked out its problem and trust again from its review. Now a stream's health is its branch's, by the same rule (`none` while I've paused it or a run holds its app closed), and an app's view says its node's problems.

### Rejected
- **The entry's health dropped from the contract, worked out in each frontend**: computing health is the core's (frontends compute nothing)

Since "a problem has one shape, and every view carries its problems", `runstatus.Problem` is merged into `runstatus.Reason`, whose fix is now `fix`, and a stream's view has no `state`. Since "the status is worked out in a package of its own", the walk, what a node passes up (`Passer`) and the health rule (`statustree.Health`) are `engine/internal/statustree`'s. Since "a stream I pause is red, and what hears it is red from below", a stream's health is its branch's with its pause among it, `none` only while a run holds its app closed.

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", what a node passes up is read from its verdict: an automation that's off (`Activity.Off`) passes up only the problems it marks `PassesPause`, and nothing below it; `Passer` went.

## Decision: status is the tree's snapshot, written by one function
Run status was written by eleven functions (a run recorded, gaps, a catch-up, setup, remotes, the daemon's problem, notifications waiting, …), each changing its part and then working health out again from the file with rules of its own (`assess`, `whyUnhealthy`, `entryState`, the stream grouping), so what one wrote another could undo, and the file held both what happened and what it meant. Now the two are apart. What happens is written to `run-facts.json` (each automation's last run, gaps, catch-up and health reset, the daemon's problem, the remotes), by small writers that only record. What it means is `run-status.json`, written by one function, `App.WriteStatus`, which grows the tree from the facts and the app as they are and writes its snapshot: each problem below the top is a reason, said once, with its fix as its detail; each automation's entry carries its own branch's worst problem; health is the worst reason. A writer of facts then calls `WriteStatus`; so do the daemon's pass and every command that changes something. Texts are worded as the snapshot is written, so it holds each one once, as words: the `Text`/`Says` pairs go. Schema 4.

### Rejected
- **One file, with the tree's writer the only one**: a run recorded in another process would wait for the tree to be grown under the file's lock, and the facts would be rewritten from what they meant
- **Keeping `setupLeft` and `turnOn`**: setup is the problems marked `setup`; a count is all the menu and the sidebar need until setup is built on them
- **Keeping each text also as a value (`Says`)**: the snapshot is only ever read as words, and two copies had to be kept in step

Since replaced, for where status lives, by "commands ask the daemon over a local socket": it's kept in the daemon's memory, and `run-status.json` went.

## Decision: every node holds its definition and its state, and the walk judges
The tree was grown by `App.Tree` into `problem.Node` values, with a case per kind of thing (an automation, a broken one, its runs, a remote, a notification waiting, an app whose reopen failed), and each producer asked the app what it needed as it judged. Now every node implements one interface, `Node` (`Name`, `Target`, `Problems()`, `Below()`), and is built holding its own definition (what I wrote) and its state (what the app knows about it now): a sign-in whether it's signed in, a permission whether it's blocked, a stream whether it loads, is trusted, paused or failing, an app whether it's running while a stream needs it, an automation its checks and its last run and gaps. `Problems` takes nothing and judges only those values, so it can't write or make a slow call, and phase 4 can move where state comes from (gatherers writing into the daemon's memory) without touching the nodes. A run's outcome is its automation's state, so a failed or stuck run and gaps are the automation's own problems, and clicking it opens that run or its gaps. `Below` is the dependency edge, and only what's directly below; one walk (`problemsBelow`) visits each node once, sets `On` to the thing it asked, and keeps its own rules: it stops below an unmet dependency, and a node can say what it passes up (see "health is one rule over one walk"). Readiness walks an automation's branch the same way, and stops a run only on its own checks and its dependencies, never on its runs. Commands record what happened and ask for status through one function (`statusChanged`), so nothing below the status tree depends on it.

### Rejected
- **A `Facts` interface handed to every producer**: one interface over every concept's reads names every concept, and every concept names it, so the concepts ran in cycles through it; a node holding its own state needs no such hub
- **Runs as nodes beside their automation**: a run's outcome is what the automation did, and readiness needs no special case once blocking is the resolve walk's rule
- **A status tree beside the dependency graph**: two traversals of the same edges, one step from drifting apart. `Below` is the dependency edge, and each walk (status, trust, resolving a run, dependents) keeps its own rules
- **Each node working out its own full status** (`Status()` on every node, since it knows what's below it): ten copies of "the worst of mine and what's below me", the walk's rules (stop below unmet, leave paused out) repeated in every node, and two nodes able to disagree on what red means. A node judges itself, and the walk combines
- **Producers taking `*App` again** (to end `Facts`' cycles): no cycles, but nothing would stop a node from reaching outside itself

## Decision: a status change is the node's, told and logged once
Notifications compared run status's reasons with `red.json`: `Status.Red` turned reasons into `routine:` and `stream:` keys, and `notifyTurnedRed` ran after each run and each pass, with its own rules for what's held, what was told and the run each had when it turned red, so a recovery needed a run since. Nothing but the notifications could see a status change, and a red or yellow that came and went left no trace. Now the write of run status, which has just built the graph, compares each node's status (its health and problems, from its own problems) with what `statuses.json` kept of it, under the same lock, so one process sees each change once. A node that turns red is told once, on the thing that's broken: a plugin two routines need is one notification, and an app that couldn't be reopened is told as its node turning red, not by the code that reopens it. One I was told about recovers once its health is `ok`, so dismissing the missed occurrence that made it red, or a permission change that reset it before a good run, is well again in the first case and owes it in the second. Held is the node's own (`held()`): an automation that's paused or busy, a stream I paused. Every change is also a log line (the node, its old and new health, the problems that appeared and cleared), kept in the file until the daemon logs it on its pass, so a change a command made is in the daemon's log too. The core and its remotes are logged, never told: the core's own problems are the dot's and setup's, and a remote's are told by its core.

### Rejected
- **Logging from whichever process saw the change**: a command's stderr isn't the daemon's log, so a run started by hand would leave no trace
- **Comparing in the daemon alone, in memory**: a run by hand that fails would wait for the next pass to be told, and a change and its undoing between two passes would never be seen
- **Keeping the run each had when it turned red**: "well again" is the node's health, which already says whether its last run succeeded; the extra key only told a dismissed miss apart from a good run

Since "commands ask the daemon over a local socket", only the daemon judges, so it logs each change as it finds it, and the lines no longer wait in `statuses.json`. Since replaced, for who tells and logs, by "a reactor never changes anything status shows": the judgement tells nothing; the status reactors hear each change and act on it.

Since "every hook the app owns belongs to a component, and only the loop writes", told once is the inbox's rule: a red notice opens its node's problem and isn't recorded again while it's open, and a recovery closes it. Since "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told", told once is the reporter's: it keeps the nodes it told turned red, saved in `state.json`, and tells only the difference.

Since "a node's verdict is what it passes up of its own, and only what will pass is held", an automation is held only while its run is going and not stuck, or queued: one I paused is told nothing by the rules that tell anything else. Since "a stream I pause is off, and what hears it is red", nothing is held for a pause, and the hooks on a stream I pause are told red, and recovered, by those rules too. Since "a stream I pause is red, and what hears it is red from below", the stream is told red, and recovered, once, and its hooks are told nothing. Since "a node shows its status, and its own problems are its verdict", a node is logged when its own problems change or it turns off or on, and told recovered once it has no problem of its own and isn't off.

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", held is that a node's own activity isn't idling.

## Decision: each kind of thing is an object, and unmet is a problem that blocks
After "every node holds its definition and its state", a dependency was still one wrapper node (`dependencyNode`) over a row and a state read from it (`read`), with a `state` interface every kind implemented (`unmet`, `problems`), and the notifications waiting and a remote's reasons were nodes of their own (`waitingNote`, `remoteReason`) though nothing depends on them. Now each kind is its own object (`SignIn`, `Permission`, `Plugin`, `ExternalApp`, `Stream`, `automation`, the app's node and a remote's): it holds its definition, its state as plain data of its own kind behind one atomic pointer, so whatever writes it swaps it whole, and, for a stream or plugin, the objects it depends on (`Below`). One object per thing in a graph (`keep`, by its key), so a sign-in five automations need is one object. Its `Problems` read only those. The notifications waiting are the app's state, and a remote's reasons the remote's, each problem saying where clicking it goes (`Opens`) when that isn't its object's own place; the app's setup problems open setup so. Unmet was never just "has an error": a failing stream, one waiting for its app and an app whose reopen failed are errors that don't stop a run or a hook listening. So a problem says whether it blocks (`Blocks`), and unmet is the first that does: the walk stops below it, and resolving refuses on it. An object's problems don't depend on the edge that reaches it: an app a shipped template installs when needed isn't unmet when a run holds it closed either, since an app that isn't there is closed. What's left of `Dependency` is what resolving, trusting and showing a thing need (`outcome`, `called`, `describe`, `resolve`).

The objects were first a second type beside each dependency, a value naming the thing (`SignIn`, `Stream`) and the object judged (`signInObject`, `streamObject`), with about twenty methods forwarding from one to the other, a factory for the object and a lookup back from it. Now the dependency is the object: a definition lists the things it needs as fresh objects, and the graph keeps one per key (`keep`), so the first to name a thing makes it and every later one gets the kept one, already defined and read. Something that only asks about a thing looks it up without keeping it (`known`), and one the graph doesn't hold yet (an app folder made by hand, before the load that follows) isn't loaded: its view says so, it isn't trusted, and none of its scripts runs, since only a load reads its definition and its approval; what's installed or always there is held (`hold`): installations, the app's node, every permission, sign-in and plugin in the set, a remote and a reactor. A dependency that can't do anything about itself is met by being there (`resolve` does nothing); only an app opens or closes, and the two rules about apps (a stream that needs one running, a plugin not connected while it needs one) ask for an app by its type. An automation is an object like the rest: defining it reads its definition (`Runnable`), and a file that won't load is its broken definition.

State is one thing: the physical reality of a node, as plain data. Whatever is computed from it (whether it's healthy, whether it's met, what's wrong) sits outside it, in the node's `Problems`. A node never goes looking outside itself for its status, only inwards: whoever finds something out writes it onto the node.

### Rejected
- **Unmet as "has an error problem"**: a failing stream would stop its hooks listening again, which phase 1 undid on purpose
- **One state interface for every kind**: a sign-in's state and a stream's have nothing in common, and the interface only existed to make the wrapper node work
- **Each gatherer keeping a store of its own, keyed by node name, and the graph rebuilt from the definitions and the stores at each judgement**: a node would find its state in someone else's store. The leaves should judge only what they hold, and the cost (objects kept in step with the definitions, an atomic pointer for each) is one reload function
- **A loader beside the gatherers**: reading what's installed and writing it onto objects is what a gatherer does, so the loader is the installations gatherer
- **A value and an object per kind**: two types for one thing, the forwarding between them, and a key built by hand in three places to find one from the other
- **Loading only the one installation a question names**: it was neither approved nor defined, so it came back trusted and with no problems

## Decision: the daemon keeps one graph, and each judgement reloads it
The objects were built again for every judgement, in the daemon too. Now the daemon keeps one graph for as long as it runs. Each judgement reloads it with the app it loaded for its pass: the object for each thing still reached is kept, by its kind and name, and gathered again; an automation is kept by its name, holding its latest definition; whatever wasn't reached is forgotten. A command builds a graph of its own for one judgement, which is the same code with nothing kept. The graph holds the pass's app, the objects never do, so nothing kept outlives the app it was gathered with.

### Rejected
- **The graph as a field of the app**: the app is loaded again every pass, and its concept would depend on the dependencies' (a cycle)
- **Judging with the app the daemon started with**: its per-app readings (sign-ins) were kept for as long as the daemon ran, so a sign-in made later never reached the daemon's status

Since "the installations are read at known moments", a judgement no longer reloads the graph: the installations gatherer does, at known moments. Since "commands ask the daemon over a local socket", a command builds no graph: only the daemon's objects are judged.

## Decision: gatherers run on the routines' clock, and only the daemon writes status while it runs
What's slow to find out (a sign-in, a permission) was read again for every judgement, by whichever process judged. Now a gatherer writes it onto the objects of its kind in the daemon's graph, and the daemon schedules each gatherer like a routine: a schedule (`@every 1m`) on the same clock, run through the same dispatcher, with its own name there; that a gatherer isn't a hook is known only to the daemon's pipeline, so it can become one later. A thing new to the graph is checked as it's added, so the first judgement, and one after installing something, has every reading. Couldn't ask isn't a bad answer: the thing keeps its reading, and the error is the gatherer's own `attention` problem until it can ask again. The wake file means a command changed something, so it starts every gatherer; a gatherer finishing, or status changing inside the daemon, makes only a pass. Since a command's own graph has none of the gatherers' readings, a command writing status while the daemon runs would undo what the daemon found, and tell about it: so while the daemon's heartbeat holds, a command only wakes it.

### Rejected
- **A command writing status from its own readings, as before**: status, and notifications with it, would go back and forth between the daemon's readings and the command's
- **A scheduler of the gatherers' own**: a second clock beside the routines', for what a routine on the clock already is
- **Every wake starting every gatherer**: a run recorded or a remote's change would check every server again
- **"Can't check" only after N failures in a row** (a reading with a failure count, 3 proposed): a count and a threshold to explain, for a hiccup the next run clears. A failed check is yellow at once, and goes the moment a check succeeds

Since "commands ask the daemon over a local socket", a command never judges, the daemon running or not. Since "a gatherer is a plain hook, and its error is its last run", a gatherer is a hook like any other, and what it couldn't ask about is its failed run.

Since "every hook the app owns belongs to a component, and only the loop writes", these are sensors, still on the routines' clock. Nothing starts every sensor any more after a wake, a command's change or a pass that added something: a sensor is woken only by the outside, its stream or the clock.

## Decision: the slow checks are gatherers, each writing only its own part of a thing's state
Whether a server answers, the backend's readiness and the plan's usage were read inline: the server only by doctor, the backend on every judgement, the usage limit only by doctor and before a run. Now each is a gatherer: `MCP servers` writes whether each plugin can be reached, `backend` and `plan usage` write their readings onto the app's node, which the graph keeps like any other. A thing's state can have more than one writer, each with its own part behind its own pointer: a plugin's being installed is read with the installations, its reachability by its gatherer. A gatherer that writes a thing's whole state (sign-ins, permissions) checks a new thing as it's added; one that writes only a part is started right after, so a slow probe never holds up a pass. A server that fails is an error on its plugin, but not one that blocks: a run still tries it. A plugin that needs an app isn't connected, since connecting would open the app. Over the usage limit is `attention`: nothing is broken, scheduled runs wait.

### Rejected
- **Checking a new plugin's server inside the pass**: a server that hangs would hold up the pass for as long as its probe lasts
- **Over the usage limit as an error**: it's a limit I set, working as meant, so the dot would be red for days of normal use
- **Connecting a plugin that needs an app**: the gatherer would open my apps every few minutes

Since "a plugin's tools are its state", the gatherer also keeps each plugin's tools, and connects a plugin that needs an app while its apps are running, which opens none.

Since "every hook the app owns belongs to a component, and only the loop writes", the slow checks are sensors, and each submits its reading as mutations rather than writing it.

## Decision: doctor is the status's problems
Doctor had its own list (`Finding`, with an area and ten kinds worded at the edge), checked inline what status didn't (servers, the usage limit, each remote's own doctor through a session), and said the same things in other words, so the two could disagree. Now it lists run status's reasons: every problem in the tree once, with its fix, in the words the dot shows. What only doctor checked is the gatherers' now, so while the daemon runs, doctor shows what it found; a remote's problems are its node's, from its status. Doctor asks the daemon to run every gatherer before it answers (see "commands ask the daemon over a local socket").

### Rejected
- **Keeping doctor's shape (`findings` with area and subject)**: the area was a kind field every reader branched on, and the subject what the problem's text already names
- **Asking each remote for its doctor**: its status already carries its problems, and a second session per remote gave the same facts in other words
- **A gatherer checking each prompt's model on a local server**: that's a property of one automation's definition against one server, so it stays in `automations check`

Since replaced, for the command, by "doctor is status --check".

## Decision: status is the tree, asked of any node at a detail
`status` was one shape, the frontends' view of the whole app (rows and reasons, each said once), from phase 2a, and nothing else could ask the daemon what it judged of one thing, or how each node stood. Now `status` is a query of the tree: a head node (the app unless I name one, by its name or its key, `sign-in:google`) and a detail. `line` is the head's verdict and a row for each automation and remote below it; `problems`, the default and what the frontends follow, adds every problem below it, each once, with its fix; `all` adds every node below it, each with its own verdict, its own problems, whether it's held, the nodes below it whose problems stop it and those directly below it. The shape stays one (`runstatus.Status`), each detail leaving out what it doesn't give, so a frontend asks for what it uses and reads nothing new. `--watch` is a `watch` request on the daemon's socket: that connection is sent its view again each time a judgement changes it, worked out then from the objects, and a `ping` when a heartbeat changes nothing. `all` carries no `validUntil`: it's printed only when its content changes, so something following it hears only changes.

### Rejected
- **A tree of nested nodes**: a sign-in five automations use would be printed five times; a flat list with keys says the same graph once
- **A shape per detail**: three types to read and generate for one answer of more or less
- **Sending every connection the whole tree, the command picking its view**: the frontends would be sent every node on every change, and a command would work out a subtree's verdict itself

Since "a node shows its status, and its own problems are its verdict", the head's health in `line`, and each node's in `all`, is its status: what it passes up, itself and below.

Since "`status` is the tree, and nothing else", the levels are `minimum`, `tree` (the default), `all` and `graph`: `line` and `problems` are gone, every level carries `validUntil` but `graph`, and the frontends follow `all`.

## Decision: doctor is status --check
Doctor had become `status` at its default detail after running every gatherer, with an exit code that fails on an error, a `--local` that left out the remotes' problems, and its own shape (`ok`, `problems`) and marks. Now it's a flag of `status`: `--check` asks the daemon to run every gatherer first and fails while a problem is an error, at any head and detail. `status` prints each problem with its mark (✗ an error, ! attention) and its fix, with or without the flag. `--local` went: a head says what to look at (`status homelab --check`), and a remote's problems are already its own. `doctor` stays as the former name: a CLI alias that implies `--check`; it answers with the status's shape.

### Rejected
- **Keeping `doctor` as a command of its own**: a second way to ask the same question, with a shape of its own
- **Keeping `--local`**: a filter nothing uses, for what a head already says

Since "`status` is the tree, and nothing else", `status --check` prints at `all` unless `--detail` says otherwise, and `status` prints a node's problems only at `all`.

## Decision: commands ask the daemon over a local socket
Run status was a file, `run-status.json`, which the daemon wrote on every pass and a command wrote too while the daemon wasn't running, from a graph of its own that had none of the gatherers' readings; a command woke the daemon with a file it looked for every 250 ms, and doctor couldn't ask it to gather. Now the daemon listens on a Unix socket in the data folder (`daemon.sock`, open only to me), speaking the serve protocol remotes already use: hello, then its status each time it changes, and answers to `status` (its latest judgement), `changed` (load the installations and read the sign-ins and permissions again, answered once it has judged, then start every other gatherer and make a pass) and `doctor` (run every gatherer and wait for them, then the same). Run status lives in its memory, and only it judges: `status`, `status --watch` and `doctor` ask it, a command that changed something asks for `changed` and waits for it, and a `serve` session follows it as `status --watch` does. When it can't be reached, they give a status with one reason, that it isn't running, with its fix, and judge nothing. The heartbeat is the daemon sending its last status again, valid for longer, so a daemon that stops answering still goes red. The socket goes before `daemon.lock` does: closed whenever its daemon's context happened to end, it could be removed after the next daemon had taken the lock and listened on the same path, leaving that one running unreachable, every command saying it wasn't. Go speaks Unix sockets on Windows 10 and later as on macOS and Linux, so it's one mechanism on every OS.

### Rejected
- **Answering a request by running the command, as `serve` does**: the command would ask the daemon, which would be waiting on it
- **Keeping the file for when the daemon is stopped**: a status nobody judges is stale the moment it stops, and it was a second way to read the same thing
- **`status` making a pass of its own**: a command that changed something has already waited for its pass, so the latest judgement is current, and a pass loads everything again
- **The status file as the channel** (the daemon its only writer, the wake file to ask, `doctor` writing a request and waiting for a newer status): no new plumbing, but files for what is the program talking to itself, which ought to be done in memory
- **Commands building a throwaway graph to judge with** (so that `run`, `trust` and a review work while the daemon is down): two judges. If something is wrong with the daemon, nothing judges for itself

Since "state lives on the objects, and one file is their saved copy", `status` and `changed` are judged when they're asked, and `changed` no longer waits for a pass.

Since "the daemon is asked to act, and its socket holds the daemon", the socket answers `status`, `watch`, `changed` and `ask`.

## Decision: the daemon is asked to act, and its socket holds the daemon
The socket had a verb for each thing a command asked of the pipeline (`stop`, `catch-up`, `dismiss-stream`, `permission`), each decoding its own arguments, and thirteen functions set on it one by one. Now a command asks the daemon three ways: a question for what the objects hold, a state change for what happened, and an act for what only the daemon can do (`stopAct`: stop a run; `catchUpAct`: start a catch-up; `permissionAct`: put up the OS's prompt; `appOpenAct` and `pluginAppsAct`: open an app, or the apps a plugin's server needs, under the daemon's holds). All three go under one verb, `ask`: each request is a type, found by its kind in one list (`requests`, which holds only what a command sends: a state change the daemon makes itself, a run's record or a sensor's reading, isn't in it, so no client can submit one) with its fields decoded into it, and the graph answers it by what it is: a state change is applied, a question answered from it, and an act handed to the daemon that holds it, which does it. Code in the daemon's own process (a plugin connecting during a run) asks the same way, through the graph instead of the socket. A run is an act too (`runAct`): any request may send log lines on the connection that asked before its answer, which a run's does as it runs, and one client loop reads them for every request. Dismissing a stream's error is a state change (`dismissedStreamError`): the error is the streams runner's state, which the graph holds. The socket holds the daemon (`daemon`: its graph, its judging, its pipeline and its permission requests), so it's the daemon concept's; a command's side of it is its own (`asking the daemon`).

### Rejected
- **Stop, catch-up and the permission prompt as questions**: a question is answered from the graph, which is below the pipeline that runs, stops and prompts; and a question changes nothing
- **A verb per act**: a decoder and a client function for each, where one of each does
- **One interface for the three, answered with the daemon** (`answer(ctx, daemon, log)`): every question would reach the daemon, which is above every concept a question belongs to, so each would depend on the daemon and the daemon on it. What the three share is the verb, the list, the decoding and the client loop, and those are one each

## Decision: state lives on the objects, and one file is their saved copy
What must outlive a restart had a file each, with its own format and its own lock: `run-facts.json` (runs, gaps, catch-ups, health resets), `trust.json`, `notifications.json`, each remote's copy of its notifications and `statuses.json` (the last verdicts), each written by whichever process recorded something, so a command and the daemon raced on them and the daemon learned of a change only when it was told to make a pass, then answered from its last judgement, up to 10 seconds later. Now the program talks to itself through memory, and storage is touched at two known moments. The daemon keeps an object for every installed thing (an automation, a stream, an app, a file that won't parse among them, each by its node name, `automation:standup`), built by walking the stores, and each holds its own state: an installation its trust, an automation its runs too; the app's object (`core`) holds my notifications and each remote's copy. On start, `state.json` is loaded onto them; after each change, they're written to it whole, when that differs from what was written last (many changes touch nothing saved: a gatherer's run, a status reactor's that changes no verdict it keeps; writing anyway rewrote a few hundred KB many times a minute with many automations), read through one generic `atomicfile.Load[T]` and written by one save, so no kind has saving code of its own. Nothing else reads or writes the file, and no judgement reads it.

What happens is a state change (`StateChange`, `Apply(g *graph)`: a run recorded, a catch-up's progress, a health reset, trusting, forgetting what I deleted, a notification recorded, acknowledged, delivered or pruned, a remote's mirrored or forgotten), written onto the objects. Only the daemon applies one, one at a time: its own directly, a command's sent over its socket (`ask`, carrying the change's kind and its fields), then judges, notifies and pushes to `status --watch`, then answers, so whatever the command asks next already reflects it. A command that needs what the objects hold, or anything judged from it, asks (`question`: the runs, the trust records, a list of notifications, the views of the automations, streams, apps, plugins, sign-ins and permissions, setup, a trust review, what blocks a run's dependencies, whether a catch-up can run) and gets the finished answer, worked out from them. A question gives up after 10 seconds, except a check's: it connects to servers, so it waits as long as the command does. While the daemon isn't running, both fail, saying so, as `status` does; a manual run and a deletion ask first, so they refuse before doing anything. Only the daemon's objects can be judged: any other process that tried would stop with an error, so a command that judges for itself fails its tests. Only the daemon's own `App`s answer from the objects; any other, a command's included, asks, even in a process that runs a daemon, so a test that runs commands against an in-process daemon goes through its socket.

Since "a reactor never changes anything status shows", the last verdicts are each reactor's memory, saved like any node's state. The `notifications` package is only the rules for a list of notifications in memory (adding under a run's cap, replacing a remote's, pruning, acknowledging), with no file or lock of its own. Gathered readings and the daemon's problem aren't saved: until every gatherer has run once since the daemon started, every node in the tree is held, so a reading not taken yet tells nothing; a remote's state is the remote keeper's, in memory.

### Rejected
- **A file per kind, as before**: a format, a lock and a writer per kind, and a command writing state the daemon then had to be told about
- **Applying a command's change in the command and asking for a pass**: two writers again, and the answer after it waited for a pass
- **The state in the file, read again at each judgement** (`Apply(a *App)`, as first built): storage became part of every question, and a node looked outside itself; it was there only because a paused automation or a stream nothing uses had no object, which every installed thing now has
- **The last verdicts on each node, or on the app's**: recording how health changed isn't a node's job, and a remote, a gatherer or a broken file comes and goes but is still compared
- **Saving gathered readings**: a saved one is only ever stale, and holding the tree until they're read again already keeps a restart from telling anything
- **Calling them actions**: an action is what a hook does
- **Every node's state on disk, keyed by name, for any process to read while the daemon is down**: every command a judge again, and storage part of every question
- **Sending a command each node's problems or state, for it to finish the answer**: a judgement in the command. It asks its real question and gets the finished answer
- **An embedded database** (bbolt, Badger, Pebble): a dependency, and a file I can't read with `cat`, for a few hundred small entries from one writer. `atomicfile`'s write-and-rename is the pattern those libraries package
- **Forgetting a name's state when a load doesn't list it**: a file that's briefly missing would come back untrusted and with no runs

Since "a remote is reached only through its protocol, and nothing of it is kept" and "a remote's session is a stream the app ships, and a plain hook on it writes onto the remote's node", no copy of a remote's notifications is saved, and a remote's node holds its connection and its latest publication in memory, written by the `reach <remote>` hook; there's no remote keeper. Since "a dependency lost mid-run keeps the failure; nothing starts health afresh", a health reset is no longer a state change.

Since "every hook the app owns belongs to a component, and only the loop writes", a state change is a mutation (`Mutation`), applied only by the loop.

## Decision: the daemon's App holds its objects
Who kept the objects was found through a map of data folders to held states, a flag on each `App` saying whether it may look there, and the state's own function for what follows a change; the daemon reached its pipeline from an `App` through three callbacks set on each one it loaded (make a pass, gather now, the streams' states), and a test's status changes reached the reactors through a function variable. Now the daemon's `App` holds its graph (`App.graph`), every `App` it loads holds the same one, and any other `App` has none, so it asks over the socket. The graph saves itself, keeps what it last wrote, and runs one function after each change: the daemon's judges and makes a pass. A change that needs the gatherers again (the computer woke up, a command changed something, a new object) marks the graph, and the daemon gathers after its pass. The streams' states are the runner's, which the pipeline puts on the graph. The graph's type and `Node` are the app concept's, since an `App` and its graph point at each other. Which hooks hear each of a stream's events is read from the hooks on the graph, not worked out again from the automations' definitions.

### Rejected
- **The map of data folders, with the flag**: a lookup where a field says it, and a second way to tell whether an `App` is the daemon's
- **Asking the automations which of them listen, for a stream's view**: the automations already depend on their streams, so the stream would reach back up through a function variable
- **The pipeline on the graph**: the graph is below the pipeline; the pass, the gathering and the streams' states are all it needs from it, and each is a mark or a reading on the graph

## Decision: the installations are read at known moments, and a judgement reads only memory
Each judgement loaded the app again (the config and every store's folder) and held an object for every installed thing, and an object was filled again the first time each judgement reached it, so every question read storage. Now the installations gatherer does that, at known moments: when the daemon starts, when the app's stream says their files changed, when a command says it changed something (`changed`), and when code in the daemon's own process writes one (installing a shipped app a run needs). A lookup never loads: a name the graph doesn't hold isn't installed as far as the daemon knows, so a question or a state change naming it fails until the next load. It keeps the app it loaded, with the settings in `config.yaml` read once with it, so one judgement sees one version of them (a command that changes a setting tells the daemon before asking it anything more), and an object for each installed thing. The load reads each store's folder once and keeps what it read of each thing (its parsed definition, or why it doesn't load) under the thing's key, before any object is defined from it; the daemon's app finds an installed thing by name, or lists a kind of them, from that, and each object's definition holds the reading it was made from rather than a copy, so a definition is held once, an object the load makes is defined from it at once (never "isn't loaded yet" for a moment), and nothing in the daemon reads the folders again between loads. A store that can't be read keeps what was installed from it until a load can. Every object's definition is written at the load, and as the object is made: what it is, whether it loads and is on, the edges to what it depends on (none for an automation that doesn't load), and an installation's approval (the checksums its trust is compared with), and compared with its trust record whenever it's asked; views and the trust review read that approval (the review after a `changed` of its own, so a file edited a moment before is what I review and what's recorded), while a run, an app's scripts about to run and a command checking on its own take the approval afresh, since what runs must be what I trusted, and compare it the node's way, with the node's record; and an automation's definition, its hook and its edges are set then, never by a judgement. A judgement, and every question, reads only what that holds and writes nothing: an automation's run health comes from its runs as they are, and a state change waits for a judgement under way, so one status is one moment. A gatherer still loads the app afresh, since reading the outside is its job, and a run still reads its own definition as it starts. Since "the dispatcher runs the hooks the daemon holds", a run reads the definition the pass loaded. Since "a gatherer is a plain hook, and its error is its last run", a gatherer reads through the app the daemon holds as it runs, not the one its pass loaded; that app remembers only its settings, and finds installations on the graph, nothing of the outside, which answers the rejection below. The daemon loads one app at a time, so the last load asked for is the one it holds: two at once (a command's `changed` and the installations stream hearing the same edit) could otherwise finish in the wrong order and leave the older settings in place.

Since "the daemon's App holds its objects", no judgement reads the disk or writes the app's node: what the app's node shows of the data folder (a conversion that failed, what one left as it was, the secrets' modes) is the `check the data folder` gatherer's reading, taken after the load has converted what an earlier version left (so a step a command left for the daemon isn't shown failed before it runs), one of its own streams failing is the `read the streams` gatherer's reading, as an installed stream's failure is, and the clock failing to tick is a state change, applied only when that failure changes. An automation's definition is written onto its node by a load, never by assessing it, unless it has none yet.

### Rejected
- **Loading only when a command says it changed something**: a file I edit or add by hand would never be seen
- **Gatherers reading through the loaded app**: it remembers what it read at the load, so doctor couldn't see a sign-in made since
- **The app keeping its own copy of each store's listing beside the objects**: two copies of every definition, each read by different code, and one went on being read after the objects had moved on
- **Loading when a lookup misses**: a load under whatever lock the asker held (a state change's, the judging lock), from a second load function that skipped what the daemon's does, leaving two readings of one moment. A thing added by hand is loaded within the stream's 2 seconds, and a command that added it says so first (`changed`)
- **Filling an object the first time a judgement reaches it**: judging wrote state, and read storage (checksums, the keychain) under its lock
- **Keeping the automation's last entry on its node**: the node said what the last judgement saw, and only a judgement refreshed it
- **Trust records fetched by a command and compared there**: a second judge of trust, in a process that holds none of the state

Since "the installations are read again when a stream of the app's own says their files changed", a pass no longer loads them: that stream's events do, as do `changed` and the daemon's start.

Trust was judged two ways: the node's (its approval against its record, kept in a memo per pair) and the `App`'s (every record fetched over the socket, then an approval taken in whatever process asked), which a run, a catch-up's check in the command, an app's scripts, a template's override and the CLI's warnings used. Now only the node judges trust: a check that needs a fresh approval hands it to the node (`trustOf`), and a command asks the daemon (`untrustedAsked`, after telling it what it changed); a run's executable is compared with the node's record. The memo went: comparing is a walk over two small approvals (plugin settings compared as JSON, since a number read back from `state.json` is another type than one parsed from YAML), and a cache needs a reason. Since "a plugin is a section of the config file; none is defined in code", there are no plugin settings, and two approvals are compared field by field (`Approval.Equal`). A deletion asks the daemon what depends on the thing first, so it refuses before doing anything when the daemon is down, and an app something needs or holds isn't deleted.

## Decision: a missed start is read from the clock's last tick
A routine that didn't start at its time was told by comparing its next run, worked out when its entry was written, with the time the status was read later. Once judging is a function asked on demand, the next run is worked out at the moment of asking, so it's never in the past, and the check could no longer fire. Now the clock's last tick is what's compared: the clock saves each tick's time with its marks, and the `read the clock` gatherer reads it onto each automation the daemon holds, every 30 seconds and at once after a wake (it's never stale), so the automation reads only its own state, and an automation that's on, scheduled and not busy is red when the first time it's due after that tick is more than 2 minutes past. Each tick handles every time due up to it, so while the clock keeps ticking nothing is ever late, and once it stops, every routine whose time passed says so. The tick's time is the clock's own record, read in by a gatherer as a run's file is by `read the runs`; read at most about a minute after the tick, it's well inside the 2 minutes. After a restart nothing is late until the gatherer has read a tick of the new daemon's, and a time it missed meanwhile is a missed run.

### Rejected
- **Writing each automation's expected next run onto its node at planning**: planning happens only after a change, so a state change would be needed after every run to move it on, and the clock already knows
- **Comparing the schedule with the last run's occurrence**: a routine turned on after its time, or run by hand since, would look late with nothing wrong
- **The pass writing the tick's time onto each automation**: a writer of state that's neither a gatherer nor a state change; and a state change on every tick would wake the daemon to tick again, without end
- **Each routine's own mark in the clock (the last time it handled)**: a routine still running past its next time isn't handed it, so its mark stays behind and it would look late while it runs

## Decision: judging is a function asked on demand, and only gatherers and state changes refresh state
A verdict and its problems are worked out by one function each time something asks (`status`, a view, "can it run?"), from what the objects hold at that moment, and nothing keeps the result: there's no list of problems to refresh, update or clear. Refreshing is the writers' job: gatherers write what's found out and state changes write what happens, and the judge only recomputes from what they wrote. Judging is a walk over a few dozen objects in memory, so asking costs nothing and an answer is never stale. The daemon's own running is read the same way: the clock saves its ticks and the stream runner each stream's state, and gatherers read them in (`read the clock`, and `read the streams`, run too as soon as the runner says a stream started or stopped failing, so a failure shows within the second rather than at the next pass). The one thing a tick writes is its own failure, as a state change applied only when that failure changes, so the change's wake-up can't make the daemon tick again and again. Finding things out is slow, so it stays on the gatherers' clocks, and only `status --check` asks for it first.

### Rejected
- **The judge refreshing before its verdict**: every question would wait on slow checks, and refreshing state is the gatherers' and the state changes' job
- **A list of problems kept and refreshed on each change**: a second copy of what the state already says, which a missed refresh leaves stale
- **Answering from the daemon's last pass**: an answer up to a pass late, and a command's change waiting for a pass before it shows

Since "every hook the app owns belongs to a component, and only the loop writes", only the loop writes state, applying what sensors and the rest submit.

## Decision: a gatherer is a plain hook, and its error is its last run
A gatherer was a type of its own beside the automations: the daemon's pipeline knew a gatherer wasn't a hook and ran it apart, and each gatherer recorded the things it couldn't ask about on itself, a node below the app with problems of its own. Now a hook is a name, a trigger, an action and its last run, and a gatherer is one: its action checks every thing of its kind and fails naming each one it couldn't ask about. The dispatcher writes every hook's last run onto it, and the app's node, which owns the gatherers, says "can't check" for each whose last run failed, so the run is the only place the error lives. A new thing reads what it can itself as it's added, and the gatherers all start after the pass that added it, so a gatherer needs no list of what it's due for. Waiting for a gatherer (doctor) is waiting for its next run to end. A gatherer takes the things it covers from the graph in memory and reaches outside only for what it checks: it drops what the app the daemon holds remembers of the outside (sign-ins, secret reads) and reads them again. Reading our own config and installations isn't a gatherer's job: the installations gatherer already holds them.

Everything about a hook is useful to a gatherer except being installable: its runs, for debugging and for judging the gatherer, and being attachable to any trigger or stream. A gatherer has no dependencies, since it's Go code and handles them the Go way. Its runs always supersede each other: a missed check simply runs next time, and ticks that pile up while one runs are one run.

### Rejected
- **A gatherer as a node below the app**: it can't be broken on its own or depended on; what's wrong is that the app can't check something (reversed: see "every hook belongs to a node, which judges its runs")
- **Each gatherer starting only for the kinds it covers**: a list per gatherer of what's new, kept for the rare time something is installed
- **Gatherers as a type of their own, sharing only the clock** (what phase 4 built): the objection was the hook's files, trust and settings, and those belong to the automation, not the hook. Our hook was bloated
- **Errors kept per thing, on each object or on the gatherer**: a second place for what its run already says, when an error should be defined once

Since replaced, for who judges a gatherer's runs, by "every hook belongs to a node, which judges its runs".

Since "every hook the app owns belongs to a component, and only the loop writes", a gatherer is a sensor, a component owning its hook; its error is still its last run.

## Decision: gatherers are the app's, one per kind of thing it checks
A gatherer is the app's code, like its other code: I never define one, and installing something never starts one. There's one per kind of thing it checks (sign-ins, permissions, MCP servers, the backend, plan usage, the latest release, …), and each run takes every thing of its kind from the graph as it is then, so nothing has to follow an installation's life to start or stop a gatherer. One slow or failing thing doesn't blind the rest, since each is checked on its own and the run's error names each one it couldn't ask about. A remote's session isn't a gatherer: it's a stream of its own per remote, and the hook that hears it (`reach <remote>`) belongs to that remote's node.

### Rejected
- **A gatherer per plugin or remote, started when it's installed**: a gatherer to start and stop with every installation, when one per kind reads the current set on every run
- **Gatherers I could define**: what the app checks about itself is the app's code, trusted as part of it, not an installation to review

Since "every hook the app owns belongs to a component, and only the loop writes", these are sensors; the remote's `reach <remote>` and the split readings (`check a permission asked for`, `read the update again`) are sensors of their own, one hook each.

## Decision: a dependency lost mid-run keeps the failure; nothing starts health afresh
The daemon kept each installation's unmet dependencies in `unmet.json` and, when they changed, started its health afresh: a run from before no longer counted, and a stream's last error was cleared. It was the one step that, from what it saw in the status, changed the status, so it couldn't be a reactor, and it covered a case that's rare: a run doesn't start while a dependency is missing, so only one going during a run fails because of it. Now nothing starts health afresh. Such a run is a failure like any other, red until the next run or until I dismiss it, and a stream's last error stays until it prints an event or I dismiss it (`streams dismiss`, a request to the daemon, which holds the streams' state). `healthReset`, `HealthResetAt`, `unmet.json` and the streams runner clearing errors went.

### Rejected
- **Marking a run that failed while a dependency was unmet, and not counting it**: covers only a failure the daemon had noticed in time, and still a rule for a rare case
- **Each node keeping when it last changed between met and unmet, and a failure older than that not counting**: saved state per node, for a case that a next run or a dismissal settles

## Decision: a gatherer polls only to keep the status current, so one that calls a rate-limited service polls slowly
A run checks its own dependencies the moment it starts (`Resolve`), so whether a run starts on a missing dependency never depends on how fresh a gatherer's reading is. A gatherer's polling only keeps the status dot current between runs. So a gatherer that calls a service with a rate limit can poll slowly: checking MCP servers, the only one that calls third parties on a timer (a hosted plugin's server), runs every 5 minutes, and checking for updates stays hours apart, since GitHub allows 60 unauthenticated requests an hour. Sign-ins read only local state and never call a service, so a token revoked by its provider shows only when a run fails.

### Rejected
- **Polling everything every minute, for a fresher dot**: it spends third parties' rate limits on a reading no run waits for
- **Checking a sign-in against its provider**: a call to a third party per sign-in per poll, to learn what the next run that uses it finds out anyway

## Decision: a hook is a trigger, an action and its last run; what I install is an automation that owns one
"Hook" named four things: `engine.Hook` (everything installed that runs, with its file, trust, settings and 27 methods), `hooks.Hook` (that thing's file), the trigger and action the dispatcher runs, and a hook as people say it (one on a stream's events). Its trigger and its action each mixed "what runs, and when" with "what an installed thing carries". Now a hook is only what runs and when: a struct of a name, a trigger (`Trigger`: the stream it hears, the clock's for a schedule, and its schedule, staleness, rate and batching), an action (`Runner`: running a due, and recording one missed) and its last run. That's everything a gatherer needs from a hook, since the only part it doesn't need is being installable. What I install is an `engine.Automation`: the node that owns a hook and carries everything about being installed (its file, folder, source and settings, trust, secrets, the prompt or the program, its dependencies, its review, memories and declared outcomes, gaps and catch-up). Its file is a `hooks.Definition`. Whether an action is a prompt or a program is the automation's business. A plain hook's runs supersede each other, so it has no gaps and no catch-up: treating each run as standing alone is the automation's. `standing()`, which gave each pass everything about a routine in one value, is gone: the automation decides whether it hands its hook to the dispatcher (`given`), and its view is built separately.

### Rejected
- **A hook that is a node** (`Hook` embedding `Node`): a node is something in the graph that can be broken and depended on, while a hook is how something runs; a node seems alien to a hook
- **`Hook` as an interface**: the variety is in the trigger and the action, so a struct of the two and the last run they made is the whole hook
- **Keeping `engine.Hook` as the name of what's installed**: the minimal hook and the installed thing would share one name, and a gatherer would be a "hook" that isn't one
- **Splitting `standing()` between the hook and the automation**: it doesn't split, because it mixed the run-status entry, the clock and what a hook hears

Since "a log is an archive, and memory holds only what it keeps", a hook has no last run of its own: its runs are an archive, and its last run is the newest entry that isn't a catch-up's.

Since "a file is read raw through one cache, which keeps what is parsed from it until it changes", the installed thing is the node alone: `engine.Automation`, its trigger and its action are gone. What an automation's file says is an `automations.Definition`, read by name and parsed when it's asked, and what differs by trigger or by action is answered by functions of it. A command asks for an automation by name.

## Decision: every hook belongs to a node, which judges its runs
The app's node judged its gatherers' runs for them ("can't check X" among its own problems), while an automation and a remote judged their own hooks' runs, so there were two rules for one thing, and `status` couldn't be asked about a gatherer. Now every hook belongs to a node, and that node judges its hook's runs: an automation does my work, a gatherer reads what's true in the world into the tree, a status reactor hears what changed in the tree and acts outward, and a remote's node hears its session. The app's own chores (pruning history, keeping apps open, reopening held apps, installing updates, catching up after a wake) are nodes of their own below the app (`chore:prune history`), each owning its hook, so a chore's failed run is an `attention` problem on it, "can't <chore>: …", as a gatherer's is: the app judges no hook's runs. A hook that acts on what a gatherer found can hear that gatherer's runs, each a `ran` event, as a hook hears a stream: connecting the MCP server hears each reading of the MCP connection, and finding gaps hears each load of the installations (and runs every 5 minutes besides: an own hook may have a schedule and a stream both). What's left in the daemon's loop is the clock: every 30 seconds it gives the clock's dues to the dispatcher and judges again (a run past its time turns red with nothing written), and only when something changed (a load, a state change, a run ending, a gatherer starting) does it work out again which hooks the clock and the streams give dues to, and which streams run. A gatherer is a node below the app (`gatherer:check sign-ins`), whose last run failed is an `attention` problem on it, "can't check X: …", passed up the walk like any other. The app's own nodes are never rows and nothing can pause, delete or edit them; they're in the tree only to be judged.

### Rejected
- **The app judging its gatherers' runs**: a second rule for "a hook's last run failed", and a gatherer that `status` can't name
- **A gatherer as an automation the app installs**: it would carry what an installation does (a file, trust, settings, lists) for Go code shipped with the app
- **Chores as the app's own hooks, judged by the app**: hooks in three shapes (gatherers and reactors nodes, chores a list the app judged, a remote's hook on its node), and the app's problems a mix of its own and its chores'
- **Connecting the MCP server in the gatherer that reads it**: `status --check` runs every gatherer, so a check would change Claude Code's config
- **Planning on every tick**: assessing every automation and syncing the streams every 30 seconds when nothing changed

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", there are no chores: each hook the app owns belongs to the node whose state it keeps or reads, and one that acts on a reading hears that node's state changes rather than another hook's runs.

Since "every hook the app owns belongs to a component, and only the loop writes", the node that owns one of the app's hooks is a component, of one of four kinds.

## Decision: a reactor never changes anything status shows
Telling me a node turned red, and logging how its verdict changed, was a step of the judgement: it judged, compared with the last verdicts it kept, recorded notifications and wrote them back, so judging changed state, and nothing stopped a step like it from writing what it would then judge again. Now those are status reactors: plain hooks the app owns, on a stream it ships (`watch the status`: each tree the status shows at `all`, as it changes, is an event). Each remembers, as its own node's state, only what it compares from the last tree it heard (per node, whether it was red and whether that was told; or its health and problems): `notify of status changes` records what turned red or recovered, `log status changes` writes each change in a verdict. A reactor acts only outward, and nothing it does changes what `status` shows, so no reactor hears another's action, and none hears its own: loops can't happen. The one mark a reactor leaves on the tree is its own run failing, which settles, since failing again changes nothing. The compiler enforces it, not review: the reactors are a package of their own (`engine/internal/reactors`), handed only the tree they heard, as plain data, and `Outward` (`Notify`, `Log`), which the engine implements; a `depguard` rule lets the package import only the status and notification types. Which nodes are told about (`notifies`) is the tree's to say, from the node's kind, so the reactor never reads a key to guess it. A reactor's memory is saved, so a restart tells nothing new. A fresh data folder starts it empty, so whatever is red at first is told, even what turned red before its first tree. Only an upgrade from before the reactors, a data folder an earlier version migrated (`migrated`), starts with no memory and takes the first tree it hears as told, so an update doesn't bring a burst.

### Rejected
- **Counting a reactor's runs and stopping a loop past a limit**: it lets a loop happen, then cuts it at an arbitrary count, and the work done meanwhile stays done
- **Each hook declaring what it reads and writes, checked for cycles**: a declaration nothing makes true, and one more thing to keep right on every hook, where a package boundary makes it impossible
- **The judgement telling, as before**: judging would change state, and every question would wait on writing notifications
- **Running the reactors straight from the judgement, with no stream** (a hook fired by "the tree changed", because `status --watch` didn't carry the tree): a second kind of trigger. A reactor is a pure hook on a stream; when the stream lacked what reactors need, `status` was made to say it, which made it the tree query
- **The first tree as the baseline whenever a reactor has no memory yet**: on a fresh install, a red that came before the reactor's first tree was never told
- **"Arborist", or "tree walker"**: names for something that tends or walks the tree, when a reactor only hears what changed in it and acts outward

Since "every hook the app owns belongs to a component, and only the loop writes", the status reactors are reporters, and remember nothing: the package is `engine/internal/reporters`, it returns the notices and lines to submit rather than calling `Outward`, and which problems were told is the inbox's (its open problems). Since "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told", `notify of status changes` keeps what it told on its own node, written by the loop as it takes each notification. The loop, not a package boundary alone, refuses anything a reporter submits but notifications.

## Decision: the dispatcher runs the hooks the daemon holds
The dispatcher knew a run only by its routine's name, so each run loaded the whole app from disk again to find the routine and its settings, and a trigger's `standing` told each pass, in one value, the routine's run-status entry, whether the clock kept it and what it heard. Now each pass gives the dispatcher a hook for each routine that has one to give: the routine decides (`given`), and the hook holds the routine, its settings and the app the pass loaded. A due run is run by the hook held under its name when its turn comes, so a pass that changed a routine changes what its waiting runs do; whether it's been paused is read again as it starts, since pausing applies to what's waiting. A rate of 0 means no limit, so a schedule's runs go through the same admission as an event's, and only an occurrence made of events has stale events to split off. The run-status entry is the routine's own.

### Rejected
- **Loading the app again for each run**: a run would read storage the daemon already holds, at an unknown moment
- **Each hook keeping its own copy of whether it's paused**: pausing between passes (by me, or by the loop pause) would let what's already waiting run

Since "one run record, on a hook that lasts, and every run through the dispatcher", an automation's hook lasts as long as its object, which builds its trigger and action from its definition and swaps them when the definition changes.

## Decision: the daemon runs what I run by hand
`run`, `start` and `fire` ran a routine in the command's own process (`start` in a detached one it spawned), so two processes recorded runs, each through its own copy of the app, and the locks between processes kept them from overlapping. Now the command asks the daemon, which runs it with the app it holds; what the run logs comes back over the same connection as `log` messages before the answer, and a background run's log is the daemon's. Closing the command (Ctrl-C) closes its connection, which stops the run. With the daemon stopped, nothing runs. This is the first step of the daemon being the only runner: catch-up and backfill follow, and then the locks between processes become memory, with runs by hand taking their turn in the dispatcher.

### Rejected
- **Relaying the log through the serve client's event queue**: a line could reach the command after the answer; reading the connection in order keeps the log before the answer
- **Writing the log to a file the command follows**: storage touched for what is the program talking to itself
- **The command running it and sending a state change when it ends**: two runners, each with its own app, and the locks between processes kept only for them

## Decision: one run record, on a hook that lasts, and every run through the dispatcher
A run was recorded twice: the automation kept its last run with its gaps (`runs` on its object), and the hook the dispatcher ran kept another, which each pass threw away with the hook. Runs by hand, catch-ups and stops still went around the dispatcher: a manual run took its turn through the locks between processes, a catch-up ran in a process of its own, and `stop` wrote a file every run polled. Now each automation's object owns one hook for as long as the daemon keeps it, and the hook's last run is the only record of how its last run went: the dispatcher's hook writes it as the run goes and as it ends, a state change like any other, saved with the automation. The automation keeps only what's its own on top: gaps, catch-up and health resets. A run someone asks for (`run`, `start`, `fire`, each gap of a catch-up) is a due like the clock's, carrying its asker: whether it's a dry run, where its log goes and who waits for the answer; a due that's dropped or can't wait answers its asker. A catch-up is a loop in the daemon, and `stop` a request to it, cancelling in memory. A hook is a trigger and an action, and holds its run record. The automation owns its hook and builds both from its definition, the trigger being as much a part of what it is as the action: its file says when it runs and what it does. When it's assessed with a changed definition, the trigger and the action are swapped in place, like any other state, so the hook and its run record stay across edits. What admits a due (paused, stale, its rate, a full wake) is the automation's own state, read by its action; the daemon hands nothing in from outside, and only says which hooks the clock and the streams give dues to. A due I asked for skips admission.

### Rejected
- **The hook writing its run only when it ends, the run writing nothing as it goes**: queued and running, and what a run learns (its session, its folder), would show only once it's over
- **A new hook per pass, with the record kept on the automation**: two records again, and a run asked for between passes would have no hook to run on
- **Runs by hand taking a turn from the dispatcher and running in the asker's goroutine**: a second way to run, with the record written outside the dispatcher
- **The automation's object as its hook's action, running whatever is held under its name, with the trigger and what admits its dues handed in each pass**: the trigger is part of the automation's definition, not the daemon's to give, and an action that's a lookup by name isn't built from anything
- **Dry runs going around the dispatcher**: they'd run beside a real run of the same automation, in the same folder

Since "a log is an archive, and memory holds only what it keeps", the record is the run's entry in its hook's runs, added when it's first recorded and changed until it ends, and a catch-up's run has one too; `state.json` no longer keeps a last run.

## Decision: the daemon runs every run, so what runs are kept apart in memory
Runs ran in several processes (the daemon, a command's, a detached catch-up), so what kept them apart were locks between processes: a routine's lock so it never overlapped itself, the run queue's lock, and each app's guard, in-use and holder files, all handed to the program so they outlived its runner. Now the daemon runs every run through its one dispatcher, so the dispatcher keeps a routine from overlapping itself and its queue is the run queue, and an app's claims (its guard, who uses it, who holds it closed) are memory on the daemon's graph. Anything outside the daemon that opens an app (`apps open`, a plugin connecting in `mcp serve`) asks it. A daemon starting fails every run it finds going as interrupted.

### Rejected
- **Keeping the file locks with the daemon as the only runner**: two mechanisms for one rule, and lock files' liveness checks for processes that are all one
- **Recording each program's process group, to find orphans at start**: a crash's case, at the cost of a record and an OS-specific check of whether a group still lives

Since "a program ends with the process that started it", a program no longer outlives a daemon that crashed, so a new daemon can't run beside it.

## Decision: a permission is checked by a hook and asked for over the socket
What the daemon found of each permission was a file, `permissions.json`, written each pass and read by whatever showed a permission; a request was another file, `permission-requests/<permission>`, which the daemon looked for every 500 ms, and after one it followed the permission with a poll of its own. Now the daemon holds an object for every permission in the set, and a plain hook on the clock, `check permissions`, asks the OS every minute, still in a fresh child process, and writes each answer onto its object; the daemon also checks once as it starts, before its first pass, so it never starts a stream on a permission it hasn't checked. `permissions request` is a request to the daemon over its socket: the daemon runs the permission's own hook, which asks the OS and then, while the prompt may still be answered or the permission turned on in System Settings, checks every 2 seconds for 3 minutes, until the permission changes; the daemon answers with what the permission's object holds once it has been checked since the request, within 3 seconds. No OS tells a process when its permissions change, so the clock and the follow after a request are what notice it.

### Rejected
- **Listening for the OS's permission changes**: no OS offers such events
- **Holding objects only for the permissions something needs**: a review of something just added would say "not checked" for the permission it's about to need, as when only what's enabled was checked
- **Keeping the last answers across restarts**: an answer from before the daemon started may be stale, and it checks before its first pass anyway

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", a request is written onto the permission as state, and the permission's state reactor hears it and asks the OS, once per request; a newer request replaces one still open, so asking again after dismissing a prompt asks again. Following the permission is reading it, so it's the gatherer's: the app's own stream `follow permission requests` prints at once after the OS was asked and every 2 seconds while the follow lasts, and `check permissions` hears it. A request answers with a check that began after the OS was asked, never one that was already under way.

Since "what a node keeps in line outside is an actuator it brings, and a background update is told by a reporter", the request over the socket runs the permission's actuator itself, and writes that the OS was asked once it has.

### Rejected
- **A request while one is open joining it**: the follow lasts 3 minutes, so a prompt dismissed and asked for again showed nothing, while the reply said it asked
- **The reactor following the permission in its run**: a reactor writing the gatherer's reading, and a run minutes long during which a new request waited

## Decision: the installations are read again when a stream of the app's own says their files changed
The daemon loaded config, settings and every installation on each pass, every 30 seconds and after every wake, to see what I edited by hand; a hand edit waited up to 30 seconds, and nothing had changed most of the time. Now the app ships a stream of its own, `watch the installations`, which polls the files under `config.yaml`, the plugins folder and the stores' folders every 2 seconds and prints an event per file added, changed or removed, and one as it starts. A sensor the app owns, `notice the files that changed`, listens to it and drops what changed from the app's cache of files, and the controller `hold what the files need` holds what they name (see "a file is read raw through one cache, which keeps what is parsed from it until it changes"). It's an ordinary stream: the same runner supervises it and the same dispatcher runs its listener, so there's no source interface. The app's own streams and gatherers are the app's, like its code: they're in no view, nothing can pause, delete, edit, trust or set them, and a stream of the app's own that fails is a problem on the app, so nothing I do by accident can damage what the app needs to run.

### Rejected
- **File-system notifications** (fsnotify): a new dependency, a watch per automation folder, and on macOS a file descriptor per file; polling a few dozen files every 2 seconds is the same on every OS
- **The stream as an installation in the streams folder, trusted by the app**: it would show in the lists and could be paused, edited or deleted, and a file I can edit isn't the app's
- **Reloading on each pass, as before**: storage read every 30 seconds for changes that happen a few times a day, and a hand edit waiting for the next pass
- **A source interface, with installed streams as one kind of source** (for the folder watch, remotes' sessions and OS events): a source struct or interface has been removed many times over. A built-in stream is an ordinary stream the app ships

Since "a stream is what produces events", it's the daemon's own code, not its binary run as a hidden `autono watch`.
Since "a hook hears the app's events on its built-in stream `app-events`", one of the app's own streams is one a hook of mine can name, and stays in no view.

## Decision: a stream is what produces events, and an installed stream is one a file describes
`streams.Stream` was shaped like a `stream.yaml`: its folder, path, description, declared events, the file's text and a program to run. The app's own streams have no file, so they filled it half empty, and since it demanded a program, each was a process running the app's own binary with a hidden command (`watch`, `wakes`, `follow`, `status --watch --events`): with three remotes, eight processes beside the daemon. A file installable as a stream had been welded onto what a stream is, as one had been onto the hook before it became a trigger and an action.

Now a stream is a name, live or polled, a line limit, the types it prints, and what produces its lines (`streams.Lines`: given its cursor, it writes lines as a program prints them). It knows nothing of files or trust. An installed stream is an Installation whose file describes a stream (`streams.Definition`: its program, mode and declared events), and its lines are what that program prints, run as before under the same trust, checked before each start. The app's own streams are plain streams whose lines come from the daemon's Go code: the same runner reads both the same way and stops either by cancelling its context, the same dispatcher hands their events to the same hooks, and their cursors and `stream-state.json` are as they were. A panic in a stream's code crashes the daemon, as one in a gatherer or a reactor does: nothing in the core recovers a panic, and launchd and systemd start the daemon again. It's the shape of `pluginapi`'s `External` and `InProcess`: one contract, filled by a program or by Go code.

### Rejected
- **Keeping the processes**: a process and about 7 MB each, to keep a crash in code the app wrote itself from taking the daemon down, when a crash in any other code of its does
- **A source interface, with installed streams one kind of source**: a second concept for what a stream already is. A stream is the source
- **Handing the runner events instead of lines**: a second way to read a stream, with the line limit, cursors and declared types checked in two places

## Decision: a remote's session is a stream the app ships, and a plain hook on it writes onto the remote's node
The daemon kept each remote's session with a keeper of its own: a gatherer and a stream in one type, which started and stopped sessions as `config.yaml` changed, made the remote's node itself, and wrote onto it everything it heard. Now the session is a stream of the app's own, like `watch the installations`: `follow <remote>`, which keeps the `serve --read-only` session (reconnecting with backoff, judging silence) and prints an event for each change in it (`connected`, `unreachable`, `incompatible`, with the problem and the hello) and for each thing the remote publishes (`status`, `rows`, `replay`, `notification`). A plain hook the remote's node owns, `reach <remote>`, listens to it and writes each event onto the node; its run fails while the session is down, and that failed run is where "can't reach <remote>" comes from. The node comes from the installations like every other: the installations gatherer holds one for each remote in `config.yaml`, and the stream runner starts and stops the session with it.

A gatherer writes only its own core's state. The remote's node is local state: how its connection stands and the latest publication as received, with which notifications my frontends have shown. Anything that changes the remote itself is a state change sent over the protocol, which the remote's own daemon applies.

The session is read-only and only listens, so it's one-way like any stream: questions and state changes open short sessions of their own, with the key that may act, as they did.

### Rejected
- **The stream's program being `ssh … serve` itself**: what `serve` prints is the protocol (a hello to check, frames up to 64 MiB, pings to time), not a stream's events, so the runner would need a second way to read a process
- **Questions and state changes through the stream's session**: it's read-only, and a stream is for what happened, not requests; a session that could act would need the key that may
- **A session per run of the stream, the runner reconnecting**: the runner's backoff (up to 5 minutes) and wake handling are for programs that fail, and a remote that's down isn't a failing program but a bad answer, said by its events

Since "a stream is what produces events", the session is kept by the daemon's own code, with one `ssh` process per remote, not by its binary run as a hidden `autono follow` beside it.

Since "every hook the app owns belongs to a component, and only the loop writes", the hook on it is the sensor `reach <remote>`, a node of its own, which submits each event as a mutation onto the remote's node.

## Decision: a remote that can't be reached says why, and the SSH agent is no node
A key with a passphrase works for the daemon's `ssh` only through an SSH agent, and a daemon started by launchd or systemd often has no `SSH_AUTH_SOCK` where my shell does, so `ssh` works when I try it and fails in the daemon. That hint was a node, `SSH agent`, below every remote: a sensor of its own read it every 5 minutes, and it offered it to the remotes above it, which put it in front of an unreachable one's fix. But the daemon's environment is fixed when it starts, so there was nothing to read again, and the agent isn't something a remote depends on: it's a reason one can't be reached. So the daemon's session says it (`remote.Follow`, which runs only in the daemon): when `ssh` refuses my key (OpenSSH's "<user>@<host>: Permission denied (<methods>).") while the process has no `SSH_AUTH_SOCK`, its `unreachable` event says so (`refusedWithoutAgent`), and the remote keeps that beside its problem, on its own node. Its why stays what `ssh` said, and its fix is what fixes it: give the daemon an SSH agent and restart it, or give the remote a key without a passphrase. The usual fix, running `ssh` myself and then `remotes check`, would both succeed from my shell while the daemon stays refused. Nothing is shared between the remotes, no node reads another, and the graph loses a node, a sensor and a line per remote. The session says only what happened; the words, "the daemon has no SSH agent", are the remote node's, which knows it's the daemon's.

### Rejected
- **The agent below the app instead**: the app's node would hold a fact only the remotes read, the graph would no longer show who uses it, and a dependency that reaches back up the graph isn't modelled
- **Keeping the node and centring it under all its remotes**: it would look better, and still claim a dependency that isn't one
- **Naming the agent on every unreachable remote**: a host that doesn't exist, or a session gone silent, was told to set `SSH_AUTH_SOCK`
- **The hint in the `ssh` transport, so every connection says it of its own process**: a command's `ssh` runs in my shell and the daemon's doesn't, and only what the daemon runs can be said to be the daemon's, which is what tells the two apart
- **Any "Permission denied" naming the agent**: a remote command that isn't executable, or a connection the network refused, says it too, and with a key that has no passphrase the agent is no cause
- **`remotes check` noting whenever the daemon has no agent**: a second rule for the same hint, shown even with no remotes at all and when every key works; the remote the daemon can't reach already says why, in `status` and `remotes list`

## Decision: a program ends with the process that started it
With every run in the daemon and nothing kept apart by files, a program that outlived a crashed daemon could run beside a new daemon's run of the same automation, or keep an app the new daemon reopens. So each program, stream and agent CLI, and what it started, ends when the process that started it does, however that ends. On macOS and Linux each runs in a process group of its own, and the starting process keeps a watcher: one `/bin/sh`, in a group of its own, that it tells of each group as it starts and as it's killed, and that kills every group still running when its input closes, which the OS does as the process ends. On Windows each is put in a job object that kills its processes when its last handle closes, which only the starting process holds.

### Rejected
- **A parent-death signal on Linux** (`Pdeathsig`): it reaches only the program itself, not what it started, and macOS needs the watcher anyway, so one mechanism serves both
- **The daemon putting itself in a job on Windows**: what it starts that must outlive it (an update) would have to break away, and a program assigned on its own is the same rule as on macOS and Linux
- **Finding orphans when the daemon starts**: a record of each group and an OS-specific check of whether it still lives, and the orphan runs until then

## Decision: setup is the setup problems
Setup was its own model: ten step kinds, each built from its own sources (the backend, the MCP connection, the apps, the dependents of each sign-in and permission, a turn-on per routine), with a `State` string per kind, worded by a switch at the edge, and frontends branching on the kinds to draw them (and taking the auto step differently). Now setup is the status's reasons marked `setup`, nothing more: what only I can set up, judged by the same walk as status, so the two always agree. Each comes with its fix, and the actions its fix offers are its commands, read from the fix at the edge, so the fix is held once: a button each, a setting's row for `settings set`, and for a trust the review of the routine or hook that needs it. Done steps, optional ones and what isn't setup (a routine that fails, a closed app, a reopen after holds that failed) leave setup; they're in status and `doctor`. Installing templates is separate from setup altogether: the installer offers them on a first install, and newer versions of installed ones are offered after an update (Template Updates). That's bare, and there should probably be more to it, but that's for later. A backend not chosen yet is setup (`attention`), and one chosen and broken (`error`); `none` is a choice. The backend's chooser is setup's, and it draws the rows Settings already has.

A routine or hook is set up when it's first turned on, so whether one that's paused is setup's comes from its own state: **never started** (paused and never trusted, as everything new starts) waits to be set up, and its own setup problems count in status and in setup; **paused afterwards** (trusted once, then turned off by me) was my choice, and raises nothing; one the app paused past its rate wasn't (see "a rate per hook, and a pause far past it"). Its node reports its own problems either way; the walk's rule stays that a paused one passes nothing up from what's below it.

### Rejected
- **Keeping the step kinds, built on the problems**: the kinds, their states and the frontends' branching were the complexity
- **Words of their own for setup** (`ask`, `commands`, a status per step): a second text for what each problem already says
- **A paused routine that changed since I trusted it as setup**: it was paused afterwards, so turning it back on is mine to choose, and its review shows what changed then
- **The backend left to Settings, with its problem only opening Settings**: choosing what runs my prompts is part of setting up
- **Leaving paused routines out of setup altogether**: something newly installed would never ask to be turned on
- **Templates as setup's first step, or a setup problem leading to them**: installing starter automations fixes nothing

## Decision: an app with no automations is grey, and isn't a problem
Having no automations isn't something wrong: nothing is broken, the app is only empty. So it raises no problem in status or setup, and the verdict is grey (`none`) where it would be green. Grey replaces only green: a problem anywhere (the app's own, a gatherer, the MCP connection, a remote) makes it yellow or red as usual, since the worst problem wins.

### Rejected
- **"No automations yet" as an `attention` problem on the app** (what it was, from phase 2a): yellow for an empty app, which needs nothing from me
- **A setup problem leading to the templates**: installing templates isn't setup (see "setup is the setup problems")

## Decision: what's kept is state, history or text from outside, each bounded its own way
Nothing the app keeps may grow without a bound. A study found what did: one page of 20 runs out of 50,000 read them all (1.3 s, 943 MB allocated), the budget meter read every run of the week in full, a model's long reason was in every status line, waiting notifications and the relay's seen IDs grew for as long as they were asked for, and the daemon's log on macOS and Windows forever. Each came from mixing three kinds of thing, so each is now bounded as its kind is. **State**, what's true now, is in memory, a fixed size per installed thing, so it grows only with what's installed, and status is judged from it without touching the disk: an automation's last run, its open occurrences (at most 1000), its waiting notifications (at most 20), the spend its budget counts. **History**, what happened, is on disk, kept by age and by count and read a page at a time. **Text from outside** (a run's reason, whether a model's, a program's or an error's; a stream's error; a remote's message; a notification's title and body) is cut where it enters: about a line (500 bytes) for anything status shows, 4 KiB for a notification's body. With every text capped, a status is what's installed times a constant, and so is its problems list, which needs no limit of its own.

### Rejected
- **Raising the limits that were hit** (the 1 MiB stream line, the reactors' input): it only moves the cliff
- **Capping status's rows**: the frontends show every installed thing
- **Status that sends only what changed**: the best in theory, but a new concept for the reactors and the remote protocol, worth it only at thousands of installs; it can be added on top later
- **Cutting text where it's shown**: every view, the relay and the reactors would each need the same rule, and the state would still hold it whole

Since "a routine's gaps are an archive of what it didn't run, opened by what happens" and "the inbox is an archive, kept by age with no count", a routine's open occurrences and the waiting notifications are logs: memory holds only what their archive keeps (the gaps open, and the notifications waiting or not yet delivered), bounded as before, by the 1000 gaps and the 20 waiting.

## Decision: a page of runs reads only its runs, the folder listing as the index
A run's file is named by its start in UTC, to the second, so the names of an automation's folder, read as times and sorted, are its runs in order: a page lists the names and reads only the runs it shows. At 50,000 runs a page takes 16 ms, the listing itself, instead of 1.3 s. `--before` is a place in that order (a start, then an ID), not a run to look for: the page after a run pruned since is still the right one, and a run of another routine is a place like any other, so neither is an error. The name is in UTC (`2026-11-19T172022Z`) because local time doesn't order: an hour repeats as summer time ends, and a time zone moved east puts new runs before old ones; an earlier version's names, in local time, are read as such. Two runs of a routine that start in the same second can't share a name, so the second takes the next free nanosecond (`…172022.000000001Z`), which still reads as its start. A dry run keeps no record and reserves no name, so it goes by its start's ID with `-dry-run`, never a kept run's. What needs a whole window reads only a run's small fields, once: the gaps and the spend as the daemon starts, and whether an occurrence has a record already when one is recorded as missed (the runs from the occurrence's time on, since its records can only be later). Every record is read with its reason cut to a line, as a reason is cut where it enters: an earlier version's records can hold a longer one, and no migration shortens them.

A record that can't be read (written by hand, or damaged) is left out of a page, which still shows the rest, and fails what reads the window (`read the runs`, naming it), so it shows as that gatherer's problem rather than not at all. It's a problem only until the gatherer next succeeds, which is as long as it lasts without a state of its own on the automation. A reserved record (the empty file a run takes as it starts, so no other run has its name) isn't a run yet: never listed, and `runs show` says there's no such run.

A routine's folder is read only when its name is a name by the app's one rule (`names.Valid`). A folder by another name (made by hand, or from before routines' names were checked) is passed over: its runs aren't listed, read or pruned, and stay on disk as they are.

### Rejected
- **An index file of runs**: a second record of the runs to keep in step with them
- **Paging by offset**: a run added between pages shifts every page by one (see "run history stays on the core that ran it, and comes a page at a time")
- **Finding `--before` among the names** (what it was): a run pruned between two pages ended the paging with an error, and a run of another routine needed an error of its own
- **The start to the nanosecond in every name** (what it was): an ID nobody can read or type, where the second is enough and a collision is rare
- **Failing a page on a record that can't be read**: one damaged file would hide every run after it
- **A problem on the automation's node for a damaged record**: state of its own, written and cleared by the gatherer, for a file that only a hand or a broken disk makes
- **Renaming every run's file to UTC**: a migration of the whole history, for an order the old names have right except across a clock change, which retention ages out

## Decision: history is kept by count as well as by age, but never inside a catch-up window
By age alone, an every-minute routine keeps some 130,000 runs (about 860 MB) over the default 90 days. So each automation keeps at most its newest `history.max-runs` (10,000) as well. Neither rule removes a run within the catch-up window of an automation whose runs stand alone: its gaps are worked out from those runs when the daemon starts, and a gap whose record was pruned would come back as "not run".

### Rejected
- **By count alone**: a routine I rarely run would keep runs from years ago
- **One count for all of history**: a busy routine would push a quiet one's runs out

Since "a routine's gaps are an archive of what it didn't run, opened by what happens", gaps aren't worked out from the runs as the daemon starts; the window's runs are still kept, for a catch-up on events runs the events its record kept, and a backfill reads which of its times already succeeded.

## Decision: a run record keeps so much of what it did
A run's record already clipped tool results (4 KiB a call, 64 KiB a run). Its calls, their arguments and the events of a batch weren't: an agent that loops makes thousands of calls, and a batch of a thousand large events was kept whole. Now a record keeps the newest 200 calls, dropped as the run makes more, so a looping run doesn't hold them all in memory either (the end of a run, where it failed or reported, matters most; `callsNotKept` counts the rest); what its outcome needs of them (each tool's last write, and whether a tool ever succeeded) is kept apart, a line per tool, so a call no longer in the record still counts. A record's writes are its calls marked `write`: the `writes` list beside them, a copy trimmed in step, went (an older record's stays in its file, read by nothing). A call's arguments are kept only up to 16 KiB as JSON (`argsSize` says how big they were), and a batch's newest events up to 256 KiB, its newest whatever its size (`eventsNotKept`): the newest because the batch's occurrence is its newest event, and a catch-up runs what was kept. Each is marked as a clipped result is, so `runs show` says what's missing.

### Rejected
- **Clipping each argument's strings**: an argument's shape (an array of thousands of short items) can be as large as its text, and a partial argument reads as if it were whole
- **Keeping the first calls**: the reason a run failed is at its end

## Decision: a routine can have only so many notifications waiting
A notification to acknowledge waits however old it is, so a routine that asks in a loop would grow the waiting list forever, and with it every status. So a routine can have at most 20 waiting; once 20 wait, the routine shows an `error` until I acknowledge some, and asking for one more is refused (the plugin's call, or the `$PA_NOTIFY` line, fails saying so). The problem shows at the cap, not only after a refusal: that needs no record that one was refused. None waiting is ever dropped: each is something I must act on. The routine's node counts its waiting ones in the notifications the app holds, which it points to, so the refusal and the problem are one rule (`notifications.File.Full`) and nothing derived from the notifications is kept beside them.

### Rejected
- **Dropping the oldest waiting**: losing what I must act on, silently
- **The problem on the app, which holds the notifications**: it's the routine that can't ask, and its row should say so
- **A count kept on the routine's node**, written whenever the notifications change: a value derived from them, kept as state and in step by hand
- **A cap for all routines together**: one routine in a loop would silence the others

## Decision: a notification keeps the time it was made, and the last recorded are kept
A notification's time is when it was made, never altered. What's kept goes by the order recorded: the last `notifications.max-kept`, those within `notifications.retention-days`. So one written after the clock stepped back (set right after running ahead) isn't pruned as it's added, behind the 200 kept, before any frontend showed it. Lists go by time, equal times in the order recorded, the later the newer, so the list and delivery agree; one stamped earlier but written later lists where its time puts it, and `--pending` holds it until it's delivered.

### Rejected
- **Stamping one no earlier than the newest one kept** (what this did first): a clock that once ran a year ahead pins every later notification to that time, so none ages out and only the count drops them
- **Taking the time as the daemon applies the change** (under the file's lock): it orders writers, but a clock stepping back still makes the next one older
- **Listing by the order recorded**: a remote's notifications are listed with mine by time, and one list can't follow two orders

Since "the inbox is an archive, kept by age with no count", reversed for what's kept: there's no count, so every one within `notifications.retention-days` is kept, by its time; a clock that ran ahead keeps one longer, and nothing drops one before any frontend showed it. Its ID is its time, as the archive names it.

## Decision: what's acknowledged is never delivered
A notification acknowledged before a frontend showed it (with `notifications ack`, or on the remote it came from before this desktop's turn) is seen already: popping it up would ask me about something I've dealt with. So `list --pending` leaves out what's acknowledged; it's still listed, and nothing is marked.

### Rejected
- **Marking it delivered as it's acknowledged**: a second write for what the filter already says, and a remote's copy would need it as well

## Decision: the app's own streams take a protocol message a line
A stream's line was at most 1 MiB, meant for other people's streams. The app's own streams carry protocol-sized things: `watch the status` a whole status tree, `follow <remote>` a remote's publications, which a protocol message allows up to 64 MiB. So the app's own take that limit, and mine keep 1 MiB. A line past its limit is never skipped silently: it's the stream's error, logged. Since "a stream is what produces events", the app's own streams are code in the daemon, but they still write lines the runner reads as it reads a program's, so the limit holds for them as it did.

### Rejected
- **One limit for all streams, raised**: a stream of mine printing a runaway line would hold 64 MiB
- **Skipping a long line quietly**: a status that never arrives looks like a daemon that's down

## Decision: a status reactor acts on the newest tree only
Each tree the status stream prints replaces the ones before it, so trees heard while a reactor is busy are replaced by the next as they wait (`Newest` on its dues: the dispatcher keeps only a due's newest event, as it's submitted and as later ones join it), rather than batched: what waits is one tree, however long the reactor takes. The cost: a red that turns green again between two of its runs isn't told.

### Rejected
- **Batching every tree**: a slow reactor holds every tree printed meanwhile
- **Reacting to each tree in turn**: it falls further behind the longer it's slow, telling of states long gone

Since "every hook the app owns belongs to a component, and only the loop writes", the status reporters act on the newest change only, each event holding the tree before and after.

## Decision: the daemon's log on macOS and Windows is capped by copying it aside and emptying it
On Linux the journal bounds the daemon's log; on macOS (launchd's `StandardOutPath`) and Windows (the file the daemon's launcher opens) it grew forever. The daemon can't reopen a file another process opened as its output, so a chore checks it every 5 minutes: past 10 MiB it's copied to `daemon.log.1` (the one previous file kept) and emptied in place, under the lock the daemon writes its lines under, so none falls between the copy and the emptying. Both writers append, so the next line lands at the start. A bug report reads the last 1 MiB of the two files, so one made just after a cap still has the log.

### Rejected
- **Renaming it and starting a new one**: the daemon's output would still go to the renamed file, which Windows doesn't allow renaming while open anyway
- **The daemon writing its own log file**: what it starts writes to its output too, and launchd and the Windows launcher already own that

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", the daemon caps it as it writes a line, with no hook: a cap that fails is a line in the log, tried again once the file has grown 1 MiB more, rather than a problem on a node.

## Decision: the week's spend is held on the app, not on each automation
The budget meter read every run of the week from history before each model run and every 5 minutes. Now the daemon holds the runs that cost something (when, how much, on which backend) for a week, read from history once as it starts and added to as each run ends, and the meter asks for them. The short window counts at most that week: a short window longer than the weekly one means nothing, and holding it would mean reading history again whenever it grew, kept in step by a key. They're held on the app rather than on each automation: the budget is the app's, and deleting an automation mustn't forget what it spent.

### Rejected
- **On each automation**: deleting one would forget its spend, so the budget could be dodged
- **Hourly sums instead of runs**: a fixed size, but the window's edge would be an hour off

A run whose model has no known price adds nothing to the spend, so that's an `attention` problem on its automation ("its runs aren't counted toward the LLM budget"), written as its run ends and saved with its runs, until a run of it is counted: it's about how that automation runs, which only its own runs say, and a prompt can name its own model. It shows whether or not a budget is set: the spend shown is short either way, the fix (a priced model, or an update that knows the price) is the same, and a budget set later would otherwise start out wrong. Before, only the run's log said so, and the budget never stopped what it didn't count.

Since "a log is an archive, and memory holds only what it keeps", the week's spend is an archive of its own, `spent/`, on the backend's node, not a list in `state.json`: it keeps the week in memory, and the prune drops what's older from the disk. It repeats each costed run's cost, which the run's record also holds, so the budget check reads a week of small entries rather than every run's record.

## Decision: a command's change is answered once the gatherers it can change have run
A command that changes something tells the daemon (`changed`), so that what it asks next reflects it. `changed` runs the installations gatherer and waits for it; then runs `read the runs` (so the gaps of a routine whose footing the command changed are read), the sign-ins' gatherer (a secret is what `auth login` and the like change: a run asked for right after could still see it signed out, as `TestProgramCommands` did in CI), the backend's and the data folder's, and waits for them; then judges and answers. The rest (servers, plan usage, permissions, apps running, the release) run after it, as after any load. The daemon waits for the same gatherers as it starts, before it answers anything, so what a command asks first (`setup --json` right after the install) isn't judged before they've read. A run asked for now never goes stale in the dispatcher's queue, so nobody waits for a run it dropped.

### Rejected
- **Waiting for every gatherer**: an MCP server's check can take 30 seconds, for changes that touch none of them
- **Reading the sign-ins, the backend and the data folder in `changed` and in the load themselves**: a gatherer's work done outside its hook, two writers of one reading, and the data folder read before the load converted it
- **Reading the sign-ins in every load**: a file event would read every secret for nothing

Since "every hook the app owns belongs to a component, and only the loop writes", the gatherers named here are sensors; no other sensor is started after a command's change. Since "writing a file is the daemon's", a command that adds or updates an automation, a stream or an app doesn't tell the daemon afterwards: the daemon writes it, holds what the files need and then answers.

## Decision: a gatherer's reading is through the app the daemon holds as it starts
A gatherer that checks a kind of thing (the backend, plan usage, sign-ins, plugins, the latest release) reads through the app the daemon holds as it starts. A load that finishes meanwhile could leave its reading one version behind (`TestAPISetupJSON` saw the backend as it was before `settings set`). A command that changed something waits for its own run of the gatherers it can change, which starts after the load and after any run of the same gatherer already going; and a load that holds something new marks every gatherer to run again after the pass. So a reading from the settings before lasts only until that run.

### Rejected
- **Checking again, once, when the app was replaced meanwhile** (as kind checks did): every load replaces the app, only some gatherers did it, and the run after the load already reads the new one
- **Dropping a stale run's readings**: a thing the load didn't read again (an existing sign-in) would keep the older reading until the next run
- **Holding loads off while a gatherer checks**: a plugin's check can take 30 seconds, and the settings a command wrote would wait for it

## Decision: a problem has one shape, and every view carries its problems
Inside the engine a problem was one type (`problem.Problem`), but it left the daemon in three shapes: a reason in the status tree (`runstatus.Reason`, its fix called `detail`), a cut-down copy in an entry's problems (`runstatus.Problem`, without its severity or where it leads), and named fields on each view: a stream's `problem`, `fix`, `untrusted`, `error` and `state`, an app's `problem`, `fix`, `untrusted`, `reopenFailed` and `reopenFix`, a routine's `untrusted` beside its problems. A thing with two problems showed one, and every frontend put them back together by kind (a routine's list filtered against `untrusted`, a stream's banner from `problem`, its failing row from `error`). Now a problem leaves in one shape, `runstatus.Reason` (`text`, `fix`, `health`, `setup` and the target it opens; `failed`, which nothing read, went), and every view carries its node's as `problems`: its branch's, as `status <name>` lists them, and anything untrusted it reaches past what blocks the walk, since that's what keeps it from being `trusted`; a routine's leave its runs to `lastRun` and its gaps, and hold what a check finds, its pause past its rate and its notifications waiting. Setup's problem is a reason with its actions. So frontends show problems one way everywhere, and the rule is one sentence: a thing's problems are a list of reasons.

What isn't a problem stays a field: whether it's trusted and what changed since (`trusted`, `changes`, the trust review), a stream's `failedAt` (when, beside its other times), a sign-in's `signedIn` and why it can't be told (`unreadable`, which the gatherer reports), a permission's `state`, `blocks` and how to grant it, an app's `running` and `runningText`. A stream's summary is `Paused`, `Stopped: …` while held, else its worst problem, as an automation's is, so a stream I paused is calm whatever else is wrong with it, and its hooks say why they can't run. A routine's own trust is told apart in `automations check` by being a setup problem it's the target of.

### Rejected
- **The fix called `detail`, as status called it**: the engine, the CLI and every view already said `fix`; only status said `detail`, and that rename was the one reason merging was rejected before
- **A view's problems as its own problems only, its dependencies' in their rows**: `automations check` and every frontend would walk the rows to say why it can't run
- **Its runs among a routine's problems**: its last run and gaps already say them, with a row and a resolve of their own
- **A stream's `state` kept beside its problems**: a kind of problem by another name, read by nothing but its summary

A view says nothing its node doesn't: a sign-in whose secrets can't be read keeps `signedIn` as last read, with `unreadable` beside it, as its node does, so it offers no sign-in its node doesn't ask for; and a view's `wontRun` comes from what blocks its walk (`statustree.Unmet`), whatever kind of thing that is, not from its permission rows.

Since "a stream I pause is red, and what hears it is red from below", a stream's summary is `Stopped: …` while held, else its worst problem, its pause among them, so a stream I paused says so, red, and its hooks are red from below.

## Decision: the status is worked out in a package of its own
What turns the tree into the status (the walk, what each node passes up, the health rule and the snapshot `watch` sends) was spread over the engine (`walk.go`, `graph.go`, `status.go`) and `runstatus/store.go`, which stored nothing: beside the contract's types it held the health rule, the snapshot's order and times, what a core serves its peers (`Status.Own`), and the words for a remote that can't be reached, a run that failed or is stuck, gaps and an automation's calm line. Now one package, `engine/internal/statustree`, turns a tree of nodes that each judge only themselves into the status the `watch` streams send. Its surface is `Node` (`Kind`, `Name`, `Target`, `Problems`, `Below`; `Key` is worked out from the first two); what a node may also say about itself (`Passer`, what it passes up; `Holder`, whether its verdict is held; `Notifier`, whether a change in it is told, which a node is unless it says not; `Shower`, the rows and remotes it shows); the walk's answers (`ProblemsBelow`, `PassedUp`, `Unmet`, `Find`); the health rule (`Health`, `Worst`); and `Tree`, one moment's judgement, whose `Status` is the snapshot of any node at a detail. A `Tree` asks each node for its problems and rows once, however many statuses are taken from it, so the daemon takes the whole status and what `serve` sends from one walk; a node shows its rows through the `Tree` it's asked from (`Shows(t)`, walking with `t.PassedUp` and the like), so a row and the reasons beside it read one moment whatever a gatherer swaps meanwhile. The package knows no kind of node: it has no field for remotes, notifications or gathering. It imports only `problem` and `runstatus`, which a `depguard` rule keeps, so it's tested alone with nodes of its own. A problem says itself as a reason (`problem.Problem.Reason`). A `Passer` says which of its own problems it passes up and whether it passes up what's below it; it can't rewrite one, so each reason is one of its node's own problems as `all` lists it, which is how the notify reactor knows a red is shown.

What stays in the engine: each node's `Problems()`, rows and view, since a node judges only what it owns; what belongs to one kind of node, said where that node judges itself: an automation's runs (stuck, failed, its gaps, its calm line: `engine/lastrun.go`) and a remote that can't be reached (`remotenode.go`); the tops a status is asked of (`engine/status.go`: the app with what's below it, once with its remotes and once without, each a value made for the question, so a question changes nothing live), with what only the app knows, the notifications waiting and whether the gatherers are still on their first run; and the daemon's own running (`judging.go`: judging on demand, keeping `updatedAt` while nothing changed, the heartbeat, telling `watch`). `runstatus` is the contract alone, with qualifying a remote's reasons and rows, which the engine and the edge both do. A core's served status leaves its remotes out by being judged without them (`StatusQuery.Own`, which `serve` asks for, and the daemon keeps from each judgement as it keeps the whole), not by filtering a status afterwards, so all of it (health, `busy`, the notifications waiting) comes from the one function.

The words that moved stay in the core, as "the edge layer" leaves to it what reads the same whatever an automation is shown as. An entry's summary is its worst problem's text, `Paused` or its calm line, so it has one writer, the automation's row; a gap's words are said once, for its problem and the row's `gapsText` alike.

### Rejected
- **The package beside the engine (`core/internal/…`), so `remote` could keep `Status.Own`**: `problem` would leave the engine with it, for one caller that only needed the status judged without its remotes
- **The health rule left in `runstatus`, as the contract's**: the contract would hold a rule again, and the package would leave out the rule it exists for
- **Every question a node may answer required on `Node`**: eleven kinds of node, most saying they pass everything up, aren't held and are told; a node says only what's its own
- **The nodes' judging in the package**: a node judges only what it owns, from its own state, and the package knows no kind
- **The calm line worded at the edge**: an entry's summary would have two writers, the core for a problem and the edge for the rest
- **The engine handing the package what only the app knows (`Tree.Remotes`, `Waiting`, `Gathering`)**: the package would know kinds; the app's node shows how many notifications wait (`Shows`) as a remote's shows its own and its rows, and the package adds them up, so the engine sets only whether the gatherers are on their first run
- **`Passing` returning the problems it passes up** (what it was first): a node could pass up a problem changed, and the reactor, matching reasons to nodes' problems, would take a red shown as one not shown
- **A row worked out on a walk of its own** (what it was first): a gatherer swapping a dependency's state mid-judgement left a row disagreeing with the reasons beside it until the next judgement
- **`serve` judging its own status, or counting its notifications itself**: each `serve` process would walk the tree again on every change and heartbeat, and its count could differ from the one its replay holds

Since "`status` is the tree, and nothing else", a status has no `busy` and no count of the notifications waiting: the head's `idling` and the automation's own problem say them.

## Decision: a red is told only where the status shows it
The notify reactor took red from every node of the tree it heard, and `all` lists every node below the head with its own problems: what only paused automations need, what's below something unmet, and a routine never started with all its own problems, though it passes up only its setup ones. So a plugin only a paused routine uses, failing to connect, was told as turning red while the status stayed grey and said nothing of it. Now a node is red when its error is among the status's reasons, the rule the dot follows. One red where the status doesn't show it keeps what the reactor remembered of it, as a held node does: it's told once something that's on needs it, and pausing and resuming what needs it tells nothing.

### Rejected
- **`all` listing only what the walk reaches, each with what it passes up**: the reactors would hear only what the status shows, but `all` is every node below the head, the whole branch to diagnose
- **`notifies` false for what nothing that's on reaches**: `notifies` is the node's kind's, and what's reached changes with every pause
- **Such a red taken as well**: pausing and resuming the one routine that needs a broken plugin would tell it again

Since "the core's own readers hear a snapshot of the tree", the status's reasons are the head's two bags: a red is told when its error reaches the head, the same rule read off the tree.

## Decision: a name in `status <name>` is what shows rows before what it needs
Names are unique among installations, not across kinds: an automation, a plugin and the plugin's sign-in can share one. The head was the first node so called in a depth-first walk from the app, so `status gmail` was the plugin gmail whenever an automation sorted before the automation gmail used it. Now a key names its node, and a name the node so called that shows rows (an automation, a remote) before what they need, then the first by key, so the answer depends on what things are, not on how the tree's edges reach them.

### Rejected
- **The one nearest the app**: how near a thing is changes with the edges, and an app is one level down only while a run holds it closed, so `status notes` could name the app during a run and the automation after it
- **Refusing a name more than one thing has**: the common case, an automation, would need its key whenever it shares a plugin's name

## Decision: a thing with nothing wrong is green unless it's off
`status <name>` of a stream, a plugin, a sign-in or a permission with nothing wrong was grey, "No automations enabled", because only the app and a routine said when they were on. Now grey is only for what's off: the app with nothing enabled, a routine I've paused, a remote with nothing enabled. What shows rows (the app, a routine, a remote) is on while one of its rows, or one below it, is enabled; anything else is on, and green with nothing wrong. The same rule gives each node's own verdict in `all`. The app's node shows how many of my notifications wait among its rows' facts, so it's something that shows rows even with none. Its node is `none` with nothing enabled, as the status is, so the log reads `core ok → none` when the last automation is turned off.

### Rejected
- **Grey for anything with no routine below it**: a signed-in sign-in isn't off, it's fine
- **A node saying whether it's on (`On()`), beside what it passes up**: the app and a remote would work out from their rows again what their rows already say, and the rule would take one more interface to explain

Since "a node shows its status, and its own problems are its verdict", a `Passer` says whether it's on (`On`, which was `PassesBelow`), and a stream I've paused is off too; what shows rows is still on by its rows. Since "a stream I pause is red, and what hears it is red from below", a stream is no `Passer`: only an automation is off.

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", only an automation is off, by its activity, and the app and a remote are on while something below them is.

## Decision: below something unmet, nothing is asked, at the head too
A head shows its whole branch whatever it passes up itself, but not below what's unmet: an untrusted stream asked for itself lists that it's untrusted, not what's wrong with the app it needs. The unmet thing is the reason, as it is for whatever depends on it, and what's below it counts once it's met.

### Rejected
- **A head showing everything below it, unmet or not**: two rules for one walk, and problems listed that fixing them wouldn't help while the unmet thing stands

## Decision: an automation's own trust problem opens its review everywhere
What fixes a trust problem is trusting, so it opens the automation's trust review in status, setup and its own view alike (`Opens`), never its failed run or its gaps, which its node's place is when it has them. Its other problems still open its node's place.

### Rejected
- **Opening the node's place, as every problem the walk finds did**: a click on "notes isn't trusted" opened a run that failed before it changed

## Decision: a routine's row shows what it passes up, also before it's started
One rule for a row: its health and summary are what it passes up. A routine never started passes up its setup problems, so its row is red with its trust problem as its summary, as setup and the status already count it; one I've paused passes up nothing and stays grey, "Paused". Since "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told", one I've paused still passes up the notifications waiting on it, so its row is yellow with them as its summary.

### Rejected
- **Grey "Paused" for every routine that isn't on**: the row said nothing was wrong while the status counted its setup problems
## Decision: a saved file that can't be read is set aside, and a failing save is a problem on the app
A `state.json` that couldn't be parsed was logged, the daemon started with nothing in it, and the first change saved over it: every trust record went without a word, and the copy that could have been repaired by hand with it. A save that failed (a full disk, a folder I can't write to) was told only to whoever applied the change, which mostly logged it, so the dot stayed green while nothing was kept. Now a saved file the daemon can't read as it starts, `state.json` or `stream-state.json` (or one of `state.json`'s entries, as its node is made), is set aside beside it, moved or, for an entry, copied, with why in `set-aside.json`, and the daemon goes on without what it couldn't read; if it can't be set aside, the file isn't saved over at all. Each copy is an `error` on the app while it's there, read by `check the data folder`, so it outlives the restart that follows an update; I repair it and put it back while the daemon is stopped, or delete it. Saving is state too, written by whoever saves: each state change records on the app whether `state.json` could be saved, a run's end whether its history could, and the stream runner whether its state could, read in by `read the streams`; each is an `error` on the app until a save succeeds. A failed save doesn't fail the change: what was applied stays applied, and the daemon judges it and wakes what it changed, as after any change; the app's problem is what says the save failed. A change refused for its save would leave behind what it had done in memory with nobody to finish it (a run filed as running that never ran, a claim on an app nobody releases), and what's lost if the daemon then stops is only what was in flight. A batch whose mutation fails partway keeps, saves and judges the ones applied before it. Like the clock's failure, it's recorded only as part of something that happens, and it names the file and why (a write's error names its target, never the temporary copy it writes first), so a save that keeps failing says the same each time, changes no status, and can't wake the daemon again and again.

### Rejected
- **Starting afresh and logging it** (what it did): what it held is lost on the first save, and nothing says why everything asks to be trusted again
- **Refusing to start**: one damaged entry would stop every routine, and only the log would say why
- **A record of the failures in `state.json` itself**: the file that can't be saved, or wasn't read
- **The reason worked out again from the copy**: a damaged entry's error is its type's, which only its node knows; a copy whose why is lost would still be shown, as "couldn't be read"
- **An attention problem**: what changes isn't kept, and a restart loses it; that's the app not working
- **Answering the change with the failed save**: the change is in memory by then, so whoever submitted it was told it failed when it hadn't, and stopped halfway (a run left as running, an app claim never released)

## Decision: the app's own notifications need the notifications permission while they're on
On macOS everything the app tells me is posted by autonomator-ui as the app, so with its notifications permission off nothing pops up, while the status said nothing about what turned red: only a routine using `notify_me` reached the permission, through the notify plugin's declaration. Now the reactor `notify of status changes`, where telling happens, depends on the permission too while `runs.failure-notifications` is on, so a denied permission is its setup problem, as any permission is for what needs it. A permission judges itself, so its problem has the shape it has everywhere (`error`, setup); turning failure notifications off is how I say I don't want them, and takes the dependency away. The notify plugin keeps its declaration: a routine that pops something up needs it, whatever the setting.

### Rejected
- **An `attention` problem for this one dependent**: a node's problem can't change with who reaches it, and a permission saying two things at once is two shapes of one problem
- **The app's node depending on it**: always, so denying notifications I don't want would be a setup step for ever, with no switch to say so
- **The notify plugin dropping its declaration**: a routine's `notify_me` would fail to pop up without a word, the same silence for a different notification

Since "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told", the reporter depends on the tool while failure notifications are on, and the permission is the tool's, always below it.

## Decision: `usage` is the daemon's reading, taken when asked
`usage` measured in the command's own process, reading the settings and the plan's usage itself, beside the `check plan usage` gatherer that writes the same report onto the app, so the Settings card and the dot were two judges of "are scheduled runs held back", minutes apart. Now `usage` asks the daemon, which runs that gatherer, waits for it and answers with its reading: one rule, and a card as fresh as before. A run still measures as it starts, which is a run checking its own dependencies.

### Rejected
- **The reading as it is, up to 5 minutes old**: a run's spend wouldn't show on the card until the next reading

## Decision: what's installed that can't be read is red
A `config.yaml` I broke keeps the daemon on the last one it read, and `hold what the files need` fails saying why. That was `attention`, as every gatherer's failed run is, but my edit isn't in effect, and the daemon can't start again with it: the next restart, an automatic update's included, stops everything. Its other failure, a store's folder it can't read, is the same: what's in it isn't run. So that gatherer's failure is an `error`, whatever it couldn't read, and the dot turns red before the restart does it.

### Rejected
- **Every gatherer's failure an `error`**: most only can't check something for a while, as when the computer is offline
- **Only a `config.yaml` that won't parse red**: the run would have to say which failure it was, for no difference I'd act on

Since "a file is read raw through one cache, which keeps what is parsed from it until it changes", a broken `config.yaml` isn't kept on the last one read: the config node, the settings, the plugins and the remotes are read from the file as it is, so what it says is unknown until it's mended. It's said once, on the config node: the app loads anyway, so the daemon starts and every command works (a key a later version wrote, as an update's setting, would otherwise stop them all, the command that would mend it among them); while it's broken no plugin from it is listed and no remote followed, and a setting falls back to its default, alone when its value is the bad part, with the rest when the file doesn't parse. What reads a setting gets the one in effect, so it doesn't repeat the config's error as its own failure.

## Decision: a failed update is a problem on the chore that installs updates
An automatic update that failed said so in a notification, which I may never see, while the dot stayed green, and one that died said nothing at all. Now `read the update` reads `update-progress.json` and whether its lock is held onto the `install updates` chore, heard from a stream of the app's own that watches the file, so the reading follows each write within 2 seconds, and every 30 seconds, since an installer that dies writes nothing more and only its lock says so. The chore judges it: an update that failed, or stopped before it finished, to a release newer than this version is an `attention` problem on it, in place of its own failed run, until one succeeds or this version catches up. While the lock is held the update is installing, however quiet it is: a build can print nothing for minutes. `update status` answers from the same reading, so what it says and what the chore judges never differ, and `update` has the daemon read it again when it fails, as any command's change does, so its own answer and the status agree. The notification on failure stays: it's what happened, and this is what stands.

### Rejected
- **Reading the file only every 30 seconds on the clock**: progress shown every few seconds while one installs would lag
- **An update quiet for 15 minutes as stuck**: a live installer would be called failed, and a day later another attempt would write over its progress
- **A problem only for automatic updates**: what failed, by hand or by itself, is the same release not installed, and the chore tries it again either way
- **No download for this computer as a problem**: a fact about the release, not something wrong here; `waiting` says it

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", what `read the update` reads is the update node's state (`update`), and that node judges it, a failed update in place of `install updates`'s failed run.

Since "what a node keeps in line outside is an actuator it brings, and a background update is told by a reporter", `install updates` is an actuator below the update node, and its failed run an `error` on it.

## Decision: a plugin's tools are its state, and an automation judges its allowlist by them
Since replaced, in two parts: by "a plugin is a section of the config file; none is defined in code", no plugin needs an app, so reading a server opens none, and none is read only while its apps run; and by "what takes two nodes to judge, the walk combines from what the nodes below offer", a tool none of a prompt's plugins offers is an `error` that stops it running, so it waits rather than starting a run that fails on it.

What a plugin offers was found out only by commands, each connecting in its own process: `plugins check` ran `plugins add`'s trial again, and `automations check` connected every server a prompt uses to match its allowlist. Neither was in the status, so a server whose update dropped a tool, or one whose tools broke, stayed green until a run failed. Now `check MCP servers` keeps the tools each plugin listed on its node, and the plugin judges them as the trial does (one listed twice, a bad input schema, none at all, a plugin folder's tool without annotations): an `error` on it. The prompt judges its own allowlist against what the plugins below it offer, read from them as it's judged and never copied onto the automation (a copy would be state worked out from other state), once every server's tools are read: a tool none offers or two offer, or one in `outcome.writes` that's read-only, is an `error` on it that doesn't stop it running, since the run itself is what fails, and a server may offer the tool again by then. `plugins check`, `automations check`, `automations create|update` and `trust --check` ask the daemon to read the servers they name now, opening their apps first as connecting always did, and match against what it read: one judge of a server's tools. A plugin that needs an app is read only while its apps are running, as last read, so the gatherer never opens them.

### Rejected
- **The automation reading its plugins' tools when judged**: a node judges only its own state
- **`check MCP servers` writing onto the automations after its check**: a gatherer writes only its own part of things of its own kind
- **An allowlist that doesn't match blocking the automation**: what a server offers can change back on its own, and a routine that skips its runs would leave gaps to catch up for a server's passing change
- **`plugins check` connecting in its own process, as before**: a second judge of the same plugin, which could say ok while the status said red
- **Every gatherer run connecting a plugin that needs an app**: it would open my apps every minute
- **The model check moving to the gatherer too**: still one automation's definition against one server (see "doctor is the status's problems"), so it stays in `automations check`

## Decision: a version that meets data a newer one converted runs nothing
A version can meet data a newer one has converted: after a downgrade, or when a newer binary runs once against the same folder. It knows none of the newer steps, so it can't tell what they moved or reshaped, and whatever it wrote would be in its own shapes, which the newer version won't convert again since its count says those steps are done. So it touches nothing. Loading converts nothing. A daemon that starts on such data stays up but runs nothing (no automation, stream, gatherer or chore, and no `state.json` read or saved): `status` shows one error, with running the version that converted it, or a later one, as its fix, and every other request gets the same why. A daemon already running when the data is converted exits the moment it reloads what's installed and finds it, writing nothing more, and its service manager starts it again: as the version that converted it, after an update, or into the refusal above, which stays up, so it can't loop (on Windows nothing restarts it until the next login or the tray opening the app, and meanwhile `status` says the daemon isn't running). Commands that edit what's installed refuse too, in the one place they all load from (`LoadForEdit`): they'd write the app's own files in this version's shapes. Commands that change only files I write myself (`config.yaml` through `settings`, `pause` and `resume`) still do: they're edits I asked for. `update` runs in its own process, so it still works.

### Rejected
- **Running the steps it knows, or what can be read**: the newer shapes are unknown to it, so it can't tell what's safe, and one wrong write is lost to the newer version for good
- **A running daemon switching into the refusal in place**: it has to stop its pipeline, its watchers and the requests in flight, and those write (interrupted runs, state changes) after it knows it mustn't; exiting writes nothing, and the restart lands in the refusal anyway
- **Exiting at start too, instead of staying up to refuse**: the service would restart it into the same exit over and over, and `status` would say only that the daemon is down, not why
- **Steps that undo a migration, for a downgrade**: a version can't undo what a later one will do (see "what an earlier version left is migrated once, in one place")

## Decision: the installer won't replace a daemon it can't restart
Replacing the app makes the running daemon exit, counting on its service manager to start the new one, so an install or update that can't reach that manager can turn a running daemon into none. A plain `ssh host command` has no `XDG_RUNTIME_DIR`, so `systemctl --user` fails even while lingering keeps the session running; the installer then removed the retired unit it couldn't stop and started nothing, and routines stopped with only a line of output saying so. So the installer finds the session itself, at `/run/user/<uid>`, whenever the shell's environment doesn't reach it. Where it still can't, and the daemon has a unit (under its name or its retired one), it stops before changing anything and fails, saying why: the app, its units and the running daemon stay as they were. With no unit there's no daemon of the installer's to keep running (one run another way, or none yet), so it updates the files as before, noting that it started nothing. On macOS the login items live in the GUI session, so without one none of them is running, and the installer puts everything in place for the next login and says so. Uninstalling isn't held back: it removes the app either way.

### Rejected
- **Installing the files and noting that the daemon must be started by hand, whatever there was** (as it was): an update that finishes with a stopped daemon looks like success, and the note is lost in an update run by a script or over ssh
- **Refusing wherever the session can't be reached**: a host with no unit, running the daemon some other way or not at all, would lose updates for nothing it could break
- **Installing the files but keeping a unit it can't stop**: the old daemon still exits when its binary is replaced, and nothing it runs under is sure to start the new one
- **Suggesting `--files-only`**: `update` can't pass it, and it removes the retired unit without stopping it

## Decision: "the plan's usage can't be read" is judged from the usage reading
The problem joins two facts: the plan's usage has kept failing to read (what `check plan usage` finds as it measures) and Claude Code's status line, which could read it instead, isn't installed (what `check the backend` finds). `check the backend` worked out the whole verdict, reading `plan-usage.json` itself, while `check plan usage` wrote that file in parallel and nothing ordered the two: a reading of the file from just before a failed fetch hid the problem until the next minute's check, so `usage` could say it can't read the plan while setup and status said nothing. Now each gatherer keeps only its own fact (the usage report says it can't be read; the backend's reading says the status line is missing) and the app's node joins them when it's judged, so the two agree the moment either changes.

### Rejected
- **Running `check the backend` after each `check plan usage`**: it orders two writers of one verdict instead of giving each its own fact, and a status asked between the two would still disagree

## Decision: a hook hears the app's events on its built-in stream `app-events`
A hook of mine should act on what the app tells me: forward a failure to a chat, light a lamp while something waits. That was `autono events`, a command following the core's own `serve --read-only`, run by a stream template, `app-events`, I installed and trusted. Since "a stream is what produces events", the app's own streams are ordinary streams of Go code in the daemon, so the app's events are one more: `app-events`, which prints `notification` (each notification once, by its ID) and `status` (each change of the app's health). A hook names it as it names any stream, by name: what it hears is a stream, installed or built in. A **built-in stream** is one of the app's own streams that a hook can hear. It's the app's code: nothing to trust, set, pause or delete, in no view (not in `streams list` or `status`; a hook's `on` says its label). A stream of mine with its name hides it: hooks on that name hear mine, as they did before there was a built-in one, and the built-in one runs again once mine is deleted. It runs whenever the daemon does, so its cursor and the IDs it printed move on with no hook listening, and a hook added later hears only what comes after. It tells a change of health as the status reactors do: not while the daemon is still gathering (every node held), and not while a node whose health changed is held, so a lasting problem isn't told again at each start. Its cursor is the newest notification it printed; restarted, it prints again what came up to an hour before it (one written late but stamped earlier still comes), never what's older than the runner remembers printing (`streams.SeenFor`), and the runner drops by ID what it already had. The template's name is the stream's, so a hook installed on it hears the built-in one without an edit: an upgrade deletes the template (any `app-events` stream whose program is the template's `events` script, which ran a command that's gone), with its settings, state and install record, keeping the stream's cursor and seen IDs and dropping the error it had.

### Rejected
- **Keeping `autono events` and its template**: a process and a session beside the daemon for what it already holds, a stream to install and trust before a hook hears anything, and a newly added hook replaying old notifications, since the stream ran only while a hook listened
- **Every own stream a hook can hear**: `watch the installations`, `watch the status` and `follow <remote>` print the daemon's own workings, whose shapes change with it; `app-events` is a contract
- **Another kind of trigger for the app's events**: a hook's trigger is a stream's events, whoever produces them
- **A name of its own for the built-in stream**: hooks written for the template would stop hearing anything until edited
- **Its name taken by the app, refusing a stream of mine named so**: a routine, hook, app or stream named `app-events` before the upgrade would stop running; renaming them for me touches every file, setting, secret and record that names them, for a name the built-in stream doesn't need to own
- **Telling health changes from the first status after a start**: the first status is read before the gatherers' first pass, so a lasting problem would be told as new at every start

Since "a node shows its status, and its own problems are its verdict", a change of health is held back while a held node's own problems differ from those last told from, not its health, which counts what's below it.

## Decision: a job pings a hook at a URL of its own, on the built-in stream `pings`
A job of mine (a backup, a cron job) should be able to say it ran, and a hook should hear it, without a stream of mine written for each. Anything that runs a job can make an HTTP request, so the daemon takes pings at a URL, and since a new source of events is an ordinary stream the app ships, they come as the events of a built-in stream, `pings`, as the app's own events come on `app-events`: `ping`, or `failed` with `?fail` (`?fail=0` is a ping, so a job can pass on its exit code with `?fail=$?`). Each hook on it has an ID of its own, kept with its secrets (`ping/<name>`): a sensor reads it for each hook on `pings` that has none in memory (however it got there: added, updated, installed from a template or written into the folder by hand), and when the keychain has none the keychain's actuator makes one, which the sensor then reads; deleting a hook deletes the ID under its name whatever it listened to last, so a hook added later under that name never inherits it. The daemon alone reads it, so no command or frontend opens the keychain for it, and `automations show` asks the daemon for the URL; no list or the rows a core publishes carries it, and a remote's hook shows none, since its loopback isn't mine. A ping is addressed to the hook its ID is for (an event's `to`), so a hook hears only its own job. The ID isn't written in the hook's file: a file copied for a second job, as the health-check example is meant to be, can't carry the first one's ID, and the secret never sits in a file I share or in an event's data. A hook listens to pings as it listens to any stream, by the one rule the daemon's pass uses (on, trusted, nothing keeping it from running), and a ping is answered by that rule too: one no listening hook's ID gets a 404, whether the ID is unknown or its hook is paused, untrusted after an edit or broken, so a job's `curl -f` sees that its ping went nowhere rather than a `200` for an event dropped without a word. The stream runs only while a hook listens: whoever never pings has no port taken, and a port that can't be taken is a problem only for whoever pings.

### Rejected
- **The ID in the hook's file**: a copy for another job would ping the first one's hook, and the secret would travel with every copy
- **One URL per hook named in it** (`/ping/<name>`): any process on the machine could ping any hook by guessing its name
- **A command (`autono ping <name>`)**: a job in a container, or one on another machine, can't run the app's CLI; a URL is reachable from anything that speaks HTTP
- **Listening whenever the daemon runs**: a port taken, and a failure to take it, for people who never ping
- **A stream template to install**: one more thing to install and trust, for what's the app's to give, as `app-events` is
- **More of a health checker's protocol** (start signals, exit codes or a log in the request): more to explain, for what a hook can't act on; ping and fail are what it needs

## Decision: pings are taken on loopback only
Scope says nothing listens beyond the machine, and remotes and the relay reach a core over SSH for that reason. The daemon takes pings on `127.0.0.1` alone, on a port the same across restarts so a job's URL stays right: by default one of my user's own (from a hash of the config file's path, between 20000 and 29999, below every OS's range for outgoing connections), or one I set (`pings.port`). Two users of one computer each run a daemon, and one fixed default would have the second fail to take it, and turn red, for nothing either did. Loopback is open to every process on the machine, other users' included, so the ID keeps them from pinging a hook (it's compared in constant time); an unknown ID is a 404 and a line in the daemon's log, which doesn't repeat the ID, at most one a minute (counting the rest), so a process or a web page knocking can't fill the log. A job on another machine reaches it through what I set up (an SSH tunnel, a proxy on my tailnet), as how my machines reach each other is mine.

### Rejected
- **Every interface**: anything on my network could reach the daemon, where Scope says nothing listens beyond the machine
- **TLS and a sign-in of its own**: on loopback there's nothing to encrypt against; beyond it, HTTPS in front is mine to set up, as for the relay
- **A new port at each start, as the MCP server's per-run ones**: every job's URL would go stale at the daemon's next start
- **One fixed default port**: two users of one computer would collide, the second's app red until they set one
- **A port derived from the user ID**: the core doesn't know its OS, and Windows has none

## Decision: an event can be addressed to one hook
A ping is for one hook, but a stream's events go to every hook listening to it. An event can name the hook it's for (`to`, in its line, which any stream may print): only that hook hears it, and every other one on the stream skips it, the app's own hooks too. It's kept with the event in history, but a hook isn't given it: it knows it's itself.

### Rejected
- **A stream per hook for pings**: a stream has one name its hooks name; one per hook means names the app makes up, in each hook's file
- **Routing by the event's data** (`data.automation`): a branch in the pipeline on one stream's data, which is the hook's to read, not the app's
- **Pings handed straight to the dispatcher, beside the streams**: a second way in for events, without a stream's deduplication, pausing and failure

## Decision: a window that closes unheard is a `missed` event, computed by the clock
A hook on a job's pings must hear when none came, which no event says. `expect`, a cron `schedule` and a `grace`, is a trigger option for any hook on events: each scheduled time opens a window that stays open for the grace, and one that closes with no event heard since it opened gives the hook a `missed` event (its `data`, the window's `from` and `until`), whatever type it listens for. The clock computes it as it computes a routine's occurrences, from two times in its state file: the window it looked at last, and when the hook last heard an event (by the event's time, one it heard and then dropped included), written only when an event is the first since a window opened, so a chatty stream costs a read, not a write, per event. "Heard since it opened", not "within it": an event late for its window but in before the clock looked (a daemon that just started) is a job that ran, not one missed. An event counts once the app has it: a ping as it's made, but a polled stream's event only when its poll brings it in, so its hook's grace must outlast the interval; and the clock looks at a window 10 seconds after it closed, so a ping made as it closed is heard first. A hook the clock isn't given (deleted, or broken) loses both times, so one added under its name starts afresh. The event's ID is its window's (`missed:<from>`) and the clock marks the window before handing it over, so it's given at most once, across restarts; its time is when the clock found it, so the hook's staleness never drops it. It's part of the trigger, so part of what's trusted: when a job is expected is a change to review.

**Before the first window, and outside windows**: windows count from when the hook is on, as a routine's occurrences do, so one that opened before it was turned on doesn't count, even if it closes after. An event outside every window runs the hook as any event does (a job that pinged late turns it green again) and closes no window. **While the daemon was down or the computer slept**: a window that closed meanwhile gets its grace again from when the clock is back (a tick more than a minute after the one before). A job asleep through its time runs late, on waking (launchd's calendar jobs, anacron), and pings a minute later: judged at once, its window would be missed and then answered, red and then green, two notifications every such morning. With its grace again, its late ping is heard first, and a job that still doesn't ping is missed after it. Only the latest window that closed meanwhile can be missed, as only a routine's latest occurrence is: the hook's health is its last run's, and one missed run says what a week of them would.

### Rejected
- **A period between pings** (a simple health checker's): a job runs at times, which cron says, and a period is one cron expression too
- **A kind of trigger of its own, or a gatherer judging how old the last ping is**: the hook's runs already carry its health and notifications; `missed` is one more event, and the hook says what it means
- **Every window missed while down**: a run for each, for one fact
- **The event's time as its window's close**: after any sleep the hook's staleness would drop it, and it would never turn red
- **Judging a window slept through at once, on waking**: a job that runs late on waking turns its hook red and green again each time
- **Grace again only after sleep, not after the daemon was down**: a computer turned off overnight, and anacron's jobs run late at boot, are the same case; the clock not having ticked says both
- **Only an event within the window counting**: a late poll would say a job that ran was missed
- **Only for `pings`**: any stream's events can be expected (a daily email, a calendar's sync)

## Decision: the health check is an example, not a template
`examples/health-check`, at the repository's root, is a hook on `pings` expecting a ping each night: its `automation.yaml` and a few lines of shell that succeed on `ping` and fail on `failed` or `missed`, each run replacing the last. It notifies nothing itself: turning red, and well again, is the app's notification (and the relay's push). It's outside `templates/`, since the app ships no templates and nothing should install it: it's copied, once per job. A test adds it with the app's own reader and fires each of its three events, so it can't drift from the app.

### Rejected
- **A template**: the app ships none, and a health check is one per job, each with its own expectation
- **Notifying from the hook**: a second notification for what turning red already says

## Decision: every installed kind is its thing and its file
An installed hook, stream or app was one struct carrying both what it is (a trigger and an action, a stream, an app's scripts) and the file it came from (its name, path, description and text), and the file's half was repeated in each: in `programs.Program`, `prompts.Prompt`, `hooks.Definition`, `streams.Definition` and `apps.ExternalApp`, with four types for a file that can't be read. Now `installation.File` is the file (its name, path, description and text) and `installation.Broken` one that can't be read; each kind's definition is its thing with the file embedded (`streams.Definition` is the file, the program and the stream's keys; `prompts.Definition` the file, the prompt, its settings' values and its template version), and the thing alone knows nothing of files: a `programs.Program` is what runs, a `prompts.Prompt` what's sent. An automation's action holds its definition rather than a copy of the file, and the definition alone builds the automation's settings. A broken hook file is kept as a routine (`userfiles.Readers.BrokenHooks`), since it can't say which it is. `edge/store` reads every description file's name and description in one place, and the engine gives each view the file's path and description the same way (`engine.FileFacts`); a file's text is added by `show` alone.

### Rejected
- **Templates embedding `installation.File`**: a template's file facts are its contract's (`name`, `description`), and its description is its `template.yaml`'s first; the embedding would save a few lines and cost a second shape for the contract
- **The edge's views sharing one struct for the file's facts**: each view's fields are described for its own kind in the contract
- **The file's text among the facts every view gets**: `list` and the `rows` a core publishes would carry every file's text, for what only `show` prints

## Decision: nothing the daemon does runs beside its graph
Three things ran on goroutines of their own beside the dispatcher: the heartbeat, a ticker renewing the status's `validUntil` every 10 seconds; a permission request, which asked the OS and then followed the permission in goroutines of the request's own; and a catch-up, a loop the pipeline kept per automation, with its own cancel. None showed in any last run, and a catch-up that couldn't start failed silently. Now a permission request runs a hook the permission's node owns, `ask for the <permission> permission`, and a catch-up a hook the automation owns, `catch up <name>`, both through the dispatcher: a run shows on its hook, `stop` stops the catch-up's hook as it stops any run, and a failed catch-up is a problem on its automation. The permission's hook records what it finds as `check permissions` does, through one state change, rather than running that hook from inside its own run. The heartbeat became the daemon's own loop: each pass makes the status valid for two ticks more, so the status stays valid exactly as long as the loop that runs everything keeps turning, where the ticker went on beating for a daemon whose loop had stopped. The daemon's first permission check is the `check permissions` hook's run, as it starts.

### Rejected
- **The heartbeat as a hook on the clock**: a clock that can't save its state gives no hook its due, so the status would lapse and read "isn't running" in place of the problem that says why
- **The heartbeat as a status reactor**: a status reactor hears only changes, and changes nothing the status shows; the heartbeat is for when nothing changes, and moves `validUntil`
- **A catch-up as its gaps handed to the dispatcher at once**: a daemon stopping mid-way would record each waiting gap as missed, where a catch-up stopped leaves them unrun
- **The permission's hook running `check permissions` from inside its run**: a hook calling the dispatcher would tie the permissions below everything that runs

Since "a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state", a permission request and a catch-up are written as their node's state, which its state reactor hears, rather than run as a hook started by the request; the catch-up's swap of its action is gone, and a catch-up already going is its automation's state. A second catch-up is refused as its request is applied, one state change at a time, so of two arriving together exactly one starts, and `stop` clears a request its reactor hasn't started. Each gap is run as a request to the daemon (`gapRun`), as a run by hand is, so the catch-up is its automation's code and needs nothing of the pipeline.

## Decision: a node says its kind, and its key is its kind and name
What a node is was only its key's prefix, written by eleven `Key()`s (`"automation:" + name`, `called() + ":" + name`, `"core"`), so a frontend drawing a node by its kind would have had to cut the key apart. Now `statustree.Node` answers `Kind()`, a `runstatus.Kind`, `runstatus.Node` carries it as `kind` (an enum in the contract, so a kind added or renamed shows in the contract and fails the edge's test until it has words), and the key is worked out in one place (`statustree.Key`): kind and name, or the kind alone for a node with no name, the one of its kind. The dependencies' `called()` was the same answer under another name and is `Kind()` now. The MCP connection, one of a kind, has no name, as the app's node hasn't, so its key stays `mcp connection` and every key in `state.json` is what it was. A kind is a word the engine already used for keys and in what a problem says ("the plugin notify …"); what it's shown as, its title and icon, is the edge's.

### Rejected
- **The kind cut from the key by whoever needs it**: the frontends would parse keys, and `core` and `mcp connection` have no prefix
- **`Kind()` beside each `Key()`**: two answers to keep in step in eleven places
- **The MCP connection named `mcp connection` and its kind the same**: a key rule with an exception for a name equal to its kind, for a name nothing reads

Since "every hook the app owns belongs to a component, and only the loop writes", a node no longer says its kind on the wire: the status's nodes carry no `kind`, the legend's words come from the node's key, and the app's own work is keyed by its component's kind (`sensor:`, `controller:`, `actuator:`, `reporter:`). The graph draws the four as one kind, `component` (a gear, hidden by default): what sets them apart is what each may submit, which the engine holds and a person reading the graph doesn't need, and four entries in the legend made the app's own machinery look like most of the app.

Since "the graph's legend is five groups, and a node says whether a file of mine defines it", `component` is no longer a word of the legend's: the four are still drawn as one kind, a gear titled Component, in the group Internal.

## Decision: the graph view is `status --detail graph`, laid out once in the edge in rings around its head
The frontends' graph of the tree needs what `all` gives (every node, its verdict and what's below it) and where to draw each. A `graph` detail is `all` with the drawing added as the status is printed (`views.StatusAt`, beside the other words the edge adds): each node's icon, place, label and summary, what clicking it opens, and each edge's route, and the drawing's size and legend. Which nodes open something is the core's to say too (`opens`, absent for a node whose target is the app's window), so neither frontend judges a target. The daemon is asked for `all` (`Detail.Nodes`), so judging is unchanged, and `line`, `problems` and `all` print as they did, with no layout run. Laying it out in Go once, at the edge, means neither frontend computes anything (they draw what they're given, scaled for zoom and pan) and the layout isn't written twice, in Swift and in Go. The tree is a graph of dependencies with no cycles: a layered drawing (Sugiyama's, as Graphviz's `dot` does it) shows what needs what, layer by layer from the head, which a force-directed one doesn't. `github.com/nulab/autog` does the layering, in pure Go: MIT, no dependencies beyond its tests', deterministic, so the drawing stays put while nothing changes, and well under a millisecond for the whole tree. Its layers, its order within each (which crosses as few edges as it can) and its Brandes–Köpf positions (each thing near what needs it, shared things between their dependents) are what's kept; the drawing then bends its rows into rings: the head at the centre, each layer a ring around it, a node's place across its row becoming its angle, one turn for the widest row. A ring is far enough out for its nearest two icons to clear each other and at least a layer's spacing past the ring inside it, so the app's own first ring, the longest (some 40 nodes), sets the drawing's size, some 2,000 points of row becoming a circle some 700 across. An edge is its route bent the same way: an edge from the head a straight spoke, one between rings a curve along them, sampled every 12 points of its sweep, so the contract still gives points and the frontends still draw lines. Each edge ends on the circle around its two icons, not at their centres, so a dimmed icon, which both apps draw see-through, shows no lines across it. The drawing is boxed tightly from 0,0, as the rows were: what's deeper sits where its row started, near the top, and a box around the head would leave as much empty below.

### Rejected
- **A command of its own** (`graph`): `status` already picks any node as the head and has the detail levels; a second command would repeat its head, its watch and its shape
- **Drawing at `all`**: `all` is what the reactors hear and what I diagnose with; laying it out each time would cost what only the graph view uses
- **The frontends laying it out**: two layouts to write and keep alike, and a frontend computing, which it never does
- **Graphviz** (`dot`, or `go-graphviz`): a binary to ship, or cgo or a WebAssembly runtime, for the same layout
- **A force-directed layout**: it moves while it settles, differs each time, and doesn't show which way a dependency goes
- **The layered drawing as rows, top to bottom**: the app's first layer is its own 40-odd nodes in one row, longer still with remotes, so the drawing was a strip some 2,000 points wide and 300 high, unreadable whole
- **Each ring's nodes spread evenly around it**: a deeper ring's few nodes would lose their place near what needs them, and the edges would cross
- **Curves in the contract** (an arc or Bézier per edge): both frontends would draw arcs and the contract would describe them, for what points 12 apart already draw

## Decision: the frontends draw the graph with no graph library
The core gives every position, route and word, so a frontend only draws: icons at points, polylines, a status dot, an overlay, and zoom and pan. On macOS that's SwiftUI (`Canvas` for the edges, views for the nodes, SF Symbols for the icons, mapped one to one from the core's icon names); in Fyne one custom widget that zooms on scroll, pans on drag, highlights on hover and opens on tap, with SVGs beside `ui/icons.go` for icons Fyne's theme lacks.

### Rejected
- **Grape** (SwiftUI): it lays out a force-directed graph of its own, which would fight the core's positions
- **fyne-x's `diagramwidget`**: experimental, its nodes can be dragged about, and it has no zoom

## Decision: on a Mac the graph moves as a map does
A Mac's trackpad scrolls both ways and pinches, so scrolling on it pans the graph and pinching zooms, as in Maps and Preview; a mouse's wheel, which scrolls one way and can't pinch, zooms around the pointer, as the issue asks and the windows app does. `hasPreciseScrollingDeltas` tells the two apart. SwiftUI has no scroll-wheel event on macOS 14, so a local `NSEvent` monitor, in a view that hit-tests as nothing, takes the scrolls over the graph, as the window's monitor takes the mouse's back and forward buttons; the graph's own views keep pointing and clicking.

### Rejected
- **The trackpad's scrolling zooming too**: two-finger scrolling is how a Mac moves around anything bigger than its window, and panning would be left to dragging
- **A view that takes only the scrolls by checking `NSApp.currentEvent` in `hitTest`**: it relies on SwiftUI hit-testing the platform views it hosts as AppKit does

## Decision: the graph's fit shows the whole drawing, and its first view stops at half size
Both apps' fit button (Zoom to Fit on a Mac) shows the whole drawing, however small that makes it, never past full size. The first view does the same when the whole is at least half size; else it's half size, so a big tree (one with many remotes) starts readable and can be zoomed out. Both are centred on the drawing. A button named for fitting that left most of the tree outside would say one thing and do another, and a first view of dots too small to tell apart says nothing.

### Rejected
- **Fit going back to the first view**: on a big tree that's half size, not the whole
- **The first view showing the whole drawing too**: a big tree's icons would start a few points across

## Decision: the graph hides kinds as it lays out, and a hidden node's dependencies hang from what needs it
Hiding a kind is the edge's, done before the layout: if the frontends only left icons out, the rings would keep their gaps (gatherers and status reactors are most of the app's first ring), and a frontend would be computing. So `status --detail graph` takes the kinds to hide, lays out the rest, and the frontends follow again when I click a kind in the legend. The flags are changes to a default, `--hide <kind>` and `--show <kind>`, not the whole set: a frontend sends only what I clicked, passing back the legend's `word`, so it knows no kind's name and not the default, and a kind that appears while the graph is open starts as the default has it. The default is the edge's own short list (`hiddenByDefault`), apart from the table of kinds, so both apps open alike and a kind added to the table isn't hidden by accident. Hiding a kind means exactly that its nodes go: what a hidden node leads to hangs from what leads to it, its edges contracted through it, so the permission a status reactor needs is still drawn, from the app, and every drawn node still hangs from the head. A hidden node stays in `nodes` without `drawn`, since `graph` is `all` with a drawing added. The head's kind is never hidden, so what the legend says is always what's drawn. The frontends keep what I clicked while the graph is open, as they keep its zoom; nothing is saved.

### Rejected
- **The frontends leaving icons out**: rings with gaps where the hidden ones were, and a frontend working out which nodes and edges remain
- **The whole set as the flag** (`--hide gatherer,reactor`, empty for none): a frontend would need the default to build its first set, a kind appearing later would show whatever the set said by omission, and the generated clients pass a repeatable flag once per value, so they can't send an empty one
- **What only hidden nodes lead to hidden too**: I'd lose things of kinds I didn't hide, like the permission the status reactor needs
- **The nodes below a hidden one drawn but unjoined**: they'd have no ring of their own to sit on, nothing saying what needs them
- **The engine's kind as the legend's word**: routines and hooks are one kind, `automation`, with two entries in the legend; each entry's word is what it draws, a section's noun for an automation
- **Saving the choice**: a newly opened graph would start from whatever I last left, and the default is what I want most of the time
- **The head taking on the hidden nodes' problems**: the edge would judge health, re-working the head's from what isn't drawn, so hiding a group would change its colour

Since "the graph's legend is five groups, and a node says whether a file of mine defines it", what's hidden and shown is a group, not a kind: `--hide` and `--show` take a group's word, the default is `hidden` in the edge's table of groups (Internal and Kindless), and the head alone is never hidden, with no entry in the legend, while other nodes of its group follow their group.

When nodes of no kind came, hidden by default, the head took on the problems of every hidden node and counted them in its health, so what was wrong with something not drawn still showed somewhere. I reversed that: the graph draws each node as the status gives it, and the edge judges no health. Hiding takes nodes out of the drawing and nothing else. Folded in, the head changed colour as I clicked the legend: the app was green in `status`, and turned yellow in the graph once I hid routines, from a routine's own problem that the status's verdict doesn't count. What's wrong with a hidden node is the core's to say, not the drawing's.

Since "a node's summary is the edge's, from the problems it carries", a drawn node's `summary` is its node's `summary`, which names the problem that makes it its colour, its own or one from below; the edge no longer words where a colour comes from (`Stopped by`, `Something below it has a problem`).

## Decision: the graph's legend is five groups, and a node says whether a file of mine defines it
The legend had an entry per kind, twelve with the head's, so it grew with every kind the app gained and said little at a glance. It's now five groups, in this order, each with one word for `--hide` and `--show`: Automation (routines, hooks, and an automation that's neither), Internal (what the app is made of: its components, the streams it has built in, its tools; hidden by default), External (what it reaches the outside through: plugins, permissions, sign-ins, apps, and the streams I installed), Remote, and Kindless (hidden by default). The groups are the edge's, a table beside the table of kinds, and each kind names its group there, so a kind added later picks one where it's defined; a node keeps its kind's icon and title, so only the legend is coarser, not the drawing. Each drawn node carries its group's word (`group`), so pointing at a legend entry lights its nodes by that word: the titles the frontends matched by no longer agree. The head has no entry, since it can't be hidden and an entry that does nothing when clicked only takes room.

A stream the app has built in (`app-events`, `pings`, its own streams) and one I installed are both keyed `stream:<name>`, and the edge sees only what a node publishes. So the status's nodes say `userDefined`: true for a node a file of mine defines (each `UserDefined`: an automation, an installed stream, an app), which `statustree` reads from `DefinedByAFile`, which `Installed` gives every one of them, as it reads `Held` and `Notifies`; the engine's `UserDefined` is `statustree.UserDefined` with its installation. The edge puts a node of an Internal kind that's user-defined in External. That's a fact about the node, read alike by every consumer, not a kind, and it holds for any other kind that later comes both built in and installed.

A word from before the groups (`component`, `routine`, `plugin`, …) is refused as any word that names no group is, so at the CLI I learn the new ones. The relay's page keeps its words in its address, which a bookmark or an open tab on my phone keeps from before, so when a core answers a page's words with a refusal (not when it can't be reached or doesn't answer in time) the relay asks it again with none, and sends the page to itself with only the words that legend has: an old link opens on the default, and the relay still knows no word of its own.

### Rejected
- **A key of its own for a built-in stream** (`built-in stream:pings`): a key is what `state.json` saves a node under and what the stream `state changes` names it by, so every saved built-in stream would need a migration, for a difference only the graph draws
- **The stream's target telling them apart** (only an installed stream opens a window of its own): that's what clicking it does, another fact; a built-in stream given a window would move to External unnoticed
- **The edge listing the built-in streams by name**: the engine's list kept twice, and an installed stream can take a built-in one's name
- **The old words kept as aliases of their groups** (`routine` for `automation`): a second vocabulary kept for good; `stream` would belong to two groups, hiding `routine` would hide hooks too, and a page with `hide=plugin` whose External chip I clicked would ask for `external` hidden and shown at once
- **The core passing over words it doesn't know**: a typo at the CLI would draw the default and say nothing
- **The relay dropping all of a refused page's words**: a still-good word beside an old one would be lost
- **Asking again whatever the failure**: a core that can't be reached, or doesn't answer in time, would take twice as long to say so on every live swap

## Decision: on the graph, each remote is a sub-centre with its automations around it, in a wedge of its own
A remote's node has nothing below it in the daemon: what it runs is the remote's, reached only through its protocol, and the status already lists it in `routines`, each with `remote`, a qualified name, its own verdict and summary, and a target that opens it there. So drawing a remote's automations is the edge's, done as it adds the drawing: each becomes a node below its remote, keyed `automation:<remote>:<name>` (a name has no colon, so no local key is one), and hiding routines or hooks hides them too. A remote gets one layer, its automations, and no other kinds, to keep the drawing quiet, and a remote that's down is drawn alone. What a remote runs isn't something it needs, so hiding remotes doesn't hang their automations from the app, as a hidden node's dependencies are: they aren't added at all, and the app's ring stays the app's.

Laid out by autog, the automations would join the second ring among the app's plugins and streams, with nothing to say which remote each runs on; so each drawn remote below the head is a sub-centre, left out of autog's layout with its automations. The turn is the app's widest row followed by each remote's spread (its circle's diameter), so each remote has a wedge to itself and the app's own tree the rest. The remotes sit on a ring a layer past the first, further where a wedge is too narrow there for its circle. A remote's automations go all the way round it, in as many even places as it has plus one, and the place facing the app stays empty for the spoke: of any arrangement on one circle this is the smallest that keeps the spoke clear, and a big remote's circle sets the drawing's size, since its wedge widens the turn and so pushes the app's first ring out too. With wedges, nothing of the app's own is drawn where a remote is, so its spoke and circle cross nothing by construction, not by luck. The cost is room near the centre: the app's first ring shares the turn's scale, so with many remotes it sits as far out as their circles need. Nine remotes running 37 automations, beside an app showing 12 of its own, draw some 1,100 points square; with its gatherers and status reactors shown, its first ring some 40 nodes, 1,250 by 1,460. An app of 40 automations and 8 plugins (900 square alone) with one remote running 60 draws 1,790 by 1,490.

### Rejected
- **The remotes' automations as nodes in the daemon's tree**: a copy of a remote's state the daemon doesn't keep, for what the status already says
- **autog laying out the remotes' automations too**: a second ring shared with the app's plugins and streams, with no circle telling which remote each runs on
- **A hidden remote's automations hanging from the app**: they'd join its first ring, a remote's prefix the only thing telling them apart, the layout this decision avoids
- **The remotes beyond all the app's rings, around the whole turn**: a bit smaller, but each spoke would cross the app's rings, and could pass through their icons
- **Each remote's automations over the far half of its circle**: it leaves the spoke clearer, but a circle twice as wide for the same count; one remote running 60 beside 40 automations of the app's drew 2,990 by 2,170
- **A down remote's automations as last heard**: verdicts nobody is checking, drawn as if they were current
- **The app's rings at their own scale, the wedges sized at the remotes' ring** (the remotes' ring found by search, as close in as leaves the app's first ring a layer inside it): 6 to 12% smaller with many small remotes, nothing with one big one, for a turn that's solved for rather than added up

## Decision: the relay asks a core for its graph as `status`, served read-only
The relay draws what a core lays out and reaches a core only through serve, which publishes the core's status at `problems`, with no drawing. So `status` is served, read-only, and the relay asks it for `detail: graph` with the `hide` and `show` its page was given, as the desktop apps run `status --detail graph`: the protocol's requests are CLI commands, so the graph needs no new shape, its answer is the existing status contract, and the core's edge lays it out as it does for my desktop. Over serve it always runs with `--local`, the core's own tree without its remotes, as everything serve gives is its own; `--local` is a flag of `status` for that, as it is of the lists. What's published isn't asked for: the publication is the verdict and its problems, which every follower hears, and the drawing is a question one page asks with its own choice of kinds, laid out only while that page is open. Serve takes only what the relay sends, `detail`, `hide` and `show`, listed on the command's `served` annotation: `--check` would let a read-only key make the daemon run every gatherer (every sign-in, permission, server and the backend checked again), which no read-only session could set off before, and a name is nothing the relay asks for; `--watch` stays out as from every tool. `--detail graph`, `--hide` and `--show` are kept from the MCP server alone (a drawing is nothing a model reads), so the values a flag offers bind its tools, not serve's. The protocol stays 6: a core older than this refuses `status` ("serve doesn't run status"), and the graph page says so where the drawing would be, as it says a core is unreachable; the relay keeps working with it otherwise, and knows nothing of versions. The relay asks again each time its page is fetched, so the live swap that follows the core's status and rows keeps it as current as the core's page, with nothing kept.

### Rejected
- **The drawing in what serve publishes**: a layout on every status change for every follower, desktops included, whether or not a graph is open, and one set of hidden kinds for all of them
- **A command of the relay's** (`graph`, or a serve message of its own): a second shape for what `status --detail graph` already answers, and a request that isn't a CLI command
- **A new protocol**: every relay and core on different versions cut off from each other until both update, for one page
- **The button shown only for cores that can answer**: the relay would know which versions draw a graph; a refusal in the core's words says it, and goes once the core updates

## Decision: on a phone the graph is a map, and its legend a row of chips
A phone has no pointer to hover, a fingertip covers several of the drawing's icons at the sizes a whole tree needs, and pinching and dragging are how anything bigger than the screen is moved, so the graph page is the drawing filling the screen, moved as a map is: pinch and drag, a double tap to zoom in, and +, − and a button that shows it all for one hand. Pointing becomes picking: a tap takes the nearest node within a fingertip (24 pixels, or its disc when that's bigger), so small icons can still be hit, and shows what the desktop's hover card does in a card along the bottom (where a thumb is, and readable at any zoom), with **Open** for what the relay has a page for, rather than opening on the tap: a tap that lands on the wrong neighbour should cost nothing. The legend is a row of chips along the bottom, each a kind's icon and title, so it says what each icon is and is the filter too: tapping a chip hides or shows its kind, a hidden one dashed and greyed, the row scrolling sideways rather than covering the drawing. Its state is the page's address (`?hide=`, `?show=`), so it survives the live swap, going to a node and coming back, and works with scripts off; with them on, a chip swaps the page in place and keeps the view. The view and the pick are kept across each swap, the view held by the drawing's centre, or by the picked node while it's still drawn, since the core frames each drawing from 0,0 and hiding a ring changes its size. Health stays a dot in each icon's corner, kept at least a few pixels across however far out I zoom, and names show from full size, as on the desktop. With scripts off the page is the whole drawing, each node a link, and the chips still filter. Icons are a sprite of SVG symbols named as the core names them, with a fallback for a name it hasn't got, so a new kind draws before it has a picture, and gets one by adding a symbol.

### Rejected
- **The desktop's legend as a panel over the drawing**: on a phone it covers a third of the screen, or needs a button to open before it says anything
- **Opening a node on the first tap**: the desktop's click, but a fingertip picks the wrong neighbour often enough that a stray tap would leave the page
- **The browser's own pinch zoom over a big image**: it zooms the bar and the legend too, and nothing can light a node's edges
- **A graph library in the page** (Cytoscape, D3): a dependency and a layout engine for what's an SVG of given positions and a few gestures
- **Names at every zoom**: below full size they overlap their neighbours

## Decision: a hook the app owns is a gatherer or a reactor, and a state reactor hears its node's state
The app's chores were nodes of their own (`chore:keep apps open`) that owned a timer and did a job on several things: what they kept wasn't their state, so the failure of a job on one app was a problem on the chore, not on that app, and each ran every 30 seconds whether anything had changed or not. Now every hook the app owns either writes what's true (a gatherer) or makes the outside match what's true (a reactor), and belongs to the node it keeps. A status reactor hears the tree. A state reactor hears its own node's state: a state change that changes a node names it, and the daemon gives a due, on the stream `changes to <key>`, to each hook its node owns there. It acts until the outside matches, then does nothing and leaves no run, so hearing a change it doesn't care about costs nothing and shows nothing. A request to act (asking for a permission, catching up) is a state change its node's reactor hears, never a hook handed an action. So `keep <app> open` is each app's, hearing what `check the apps` reads of it; `install updates` is the update's (a node of its own, `update`, whose state is the release and the update's progress); `connect the MCP server` the MCP connection's; `ask for the <permission> permission` each permission's; `catch up <name>` each automation's. Hearing a wake is reading something true, so `read the wakes` is a gatherer. Pruning history keeps runs within bounds that move with the clock, not with a write, so `prune history` stays on the clock, owned by the run history (`history`), the node a run whose record can't be saved is a problem on. Capping the daemon's log is done as a line is written, so it isn't a hook at all. A gatherer is the only writer of what it reads: a reactor acts on the outside and waits for the next reading, so who writes a node's reading has one answer. Gatherers are held as nodes like the others, so the app's own nodes are every held node the app owns, and its own hooks theirs: one walk, with no list of them kept beside the graph.

### Rejected
- **Reactors on the clock, reading their node's state each tick**: a run every 30 seconds per app whether or not anything changed, and a reaction that lags its cause by up to a tick
- **One state reactor on the app hearing every state change**: a job over every node again, its failure on the app rather than on the thing that failed
- **Pruning history and installing updates on the app's node**: the app's problems a mix of its own and its hooks', as with chores judged by the app
- **A hook that caps the daemon's log**: it keeps no node's state; capping where the line is written needs no timer, and a log that can't be capped is told in the log itself
- **A reactor confirming what it did by writing its node's reading**: two writers of one reading, the reactor's copying what the gatherer read before it acted, so it could undo a newer reading

Since replaced by "every hook the app owns belongs to a component, and only the loop writes": the gatherers are sensors and the status reactors reporters. State reactors stay hooks on their nodes until they become actuators. `catch up <name>` is gone since "the dispatcher lets a run through on facts": a catch-up is the dispatcher's.

Since "what a node keeps in line outside is an actuator it brings, and a background update is told by a reporter", there are no state reactors: what kept a node's state outside is an actuator the node brings, below it, which writes no memory.

## Decision: a reading that changes nothing costs nothing
Every gatherer's reading is a state change, so its node's reactor hears it, and each was judged and planned after, and `state.json` worked out again: `check the apps` alone is one per kept app every 30 seconds, where a reading in memory had cost nothing. With 30 apps kept open, an idle daemon took about 40% more CPU than one whose readings were in memory. Now a reading answers whether it finds what its node already holds (`unchanged`); one that does is applied, and its node's state reactor still hears it, but it isn't saved, judged or planned after. A hook's run doesn't wake the daemon's loop either: what it changed is judged, and the judgement wakes the loop. A run that submitted only what changes nothing had woken it, and so planned again: on every judgement, the reporter that tells of open problems submits each one again, for the inbox to find it already holds; and every 30 seconds, a sensor on the clock read what it already held, so each heartbeat planned twice and moved the clock's mark twice, saving `state.json` twice. So the loop still plans only after a change, and that idle daemon costs what it did before readings were state changes.

### Rejected
- **Not telling the reactor of a reading that changes nothing**: a reactor waiting out a pause (an app's 5 minutes after a failed open, the MCP server's next try) would wait for a change that may never come
- **Readings back in memory, outside state changes**: a second way to write state, which no reactor could hear
- **Waking the loop after any run that submitted something**: a submission that changes nothing replans as if it did, and with one problem open every judgement is followed by a plan

Since "a mutation's `apply` returns what it changed", a reading that finds what its node already holds returns nothing, so nothing that hears its node runs either: an actuator waiting out a pause (an app's 5 minutes after a failed open) asks to be run again when the pause is up (`Again`), and waits for no change.

## Decision: every hook the app owns belongs to a component, and only the loop writes
The app's own work was gatherers, status reactors and state reactors: plain hooks whose actions wrote onto nodes themselves (`a.change`, a node's `change`, a store), so nothing but review held who may write what, and a reactor's memory was state of its own. Now every hook the app owns belongs to a component, a node below the app of one of four kinds, each a `Flow`: a sensor reads the outside and writes memory, a controller reads memory and writes it, an actuator changes the outside to match memory, and a reporter hears the status and tells. An action never writes: it submits `Changes` (mutations, and notifications that are notices or log lines), and the loop holds them to the submitter's `Flow`, refusing what its kind may not submit and failing the run, then applies them under one lock, saves once, and judges and wakes what's due after the lock is let go. `submit` returns once applied, so what an action reads next already holds it. A component's run gets an entry only when it submitted something or failed, or when its last run had failed, so a success clears that failure. The reporters remember nothing: which problems I was told about is the inbox's (`open`), so a red notice is recorded only while its problem isn't open, and a recovery only while it is; an upgrade moves what the status reactor had told into it (`openRedsOnTheInbox`). The mutations, `Flow` and `Action` are a vocabulary of their own (`engine/changes.go`) below the loop, so a hook can name them without depending on what applies them.

### Rejected
- **A queue and a goroutine for the loop**: every submission would wait for its turn anyway, and an action couldn't read what it just submitted without waiting on a reply
- **Checking the flow only with a lint rule**: a rule holds what code may call, not what a run submits; the loop sees every submission, so it refuses at the line that made it
- **The reporter keeping what it told, as before**: two places for one fact, the reporter's memory and the inbox's notices, and a restart's burst prevented by a flag (since reversed by "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told": the inbox went, so the reporter's is the one place, saved in `state.json`)
- **A sensor's run recorded every time**: the run history fills with readings that found nothing new, every minute, for every sensor
- **Starting every sensor after a wake, a command's change or a pass that added something**: a sensor woken by the app's own memory closes a loop inside the app; each reads within its own period instead

## Decision: a log is an archive, and memory holds only what it keeps
A run's record was two copies: its file in `history/`, written outside the loop as the run ended (and reserved empty as it started), and the hook's last run in memory, saved in `state.json`, which a failed save or a crash could set apart from the file. Now a log is an `archive.Archive`: one JSON file per entry in its own folder, named by the entry's time, written only by the loop (`Append`, `Change`, `Drop`), and each archive says which entries it also keeps in memory, and in what form (an automation's runs: its newest 3 and its last hour, without events or a result's text). That copy is the only one: what a hook's last run is, whether a run is still going, and what interrupted runs a start must close are read from it, and a restart reads them back from the files. A run's entry is added as it's first recorded and changed as it goes, so the run going now is its hook's newest entry. A component's runs are an archive in memory only. The run history node goes: a record that can't be written is a problem on the data folder, and pruning is a sensor that lists what's past its retention and submits what to drop. Kept entries are in the order of their time, not their name: a run's time moves as it goes from queued to running, and the run going now must be its hook's newest, so a restart sorts what it reads back the same way.

### Rejected
- **One file per archive, appended to**: a change to an entry would be a second line for it, and dropping old ones a rewrite of the whole file; one file each is what `history/` already was, so the runs' records stay where they are
- **Keeping logs in `state.json`**: it's written whole on every change, so a growing log makes every save slower, and a fact's backup isn't a log's truth
- **A database**: a dependency and a format for what files already do, and records I can no longer read with a text editor
- **Writing a run's record outside the loop, and only the outcome through it**: two writes of one fact, which is how the last run and its file came apart
- **Keeping entries in the order of their names**: a name is fixed when its entry is filed, so a queued run that starts after a later one was dropped while it waited wouldn't be its hook's newest

## Decision: a check, not the compiler, holds that only the loop writes a node
The components live in package `engine`, beside the graph, so Go can't stop an action from storing onto a node. `make loopwrites` (`tools/loopwrites`, its own module, as `tools/coupling` is) loads the engine with its types and finds every write to a node's field: a store, swap or add on an atomic field, or an assignment, on a type that is a node or is held by one. A write is the loop's when it's inside a `Mutation`'s `apply`, inside a function converted to one (`changing`), or in a function every caller of which is the loop's, followed through calls on an interface too; a node being made, a local from a literal or a `new…` function, isn't in the graph yet. A node's pointer to the graph (to whatever holds nodes) is how it asks, not what it holds, so the graph's own fields aren't a node's. Anything else fails, unless `core/internal/engine/writers.txt` names its function or file with why: the loop itself, a node joining the graph taking its facts from `state.json`, the migrations, and the interim writers, each with the phase that moves it. A line that no longer excuses a write fails too, so the list only shrinks. It also follows every action a hook is made with (an argument of a function that makes a hook or a component, or a hook's `act`) through the calls it makes, and fails where one reaches the loop other than through the `submit` it's handed: `App.change`, the loop's `apply`, `take` or `submit`, or a request that isn't a question. The loop holds a submission to its component's `Flow` only in `submit`, so a change made any other way would skip it. A function value the action calls, which a reading of the code can't follow, is review's. It runs in `make lint` and in CI, and fails, unlike `make coupling`: a write outside the loop is a bug, not a boundary still to be understood. That only sensors and actuators touch the outside isn't checked by it: a component's kind is set when it's made, which a reading of the code can't follow; the reporters' package allows only the imports a reporter needs, and review holds the rest until the components move out of `engine`.

### Rejected
- **A golangci-lint plugin**: a custom build of golangci-lint in CI and on every machine, for one check
- **A test in the engine**: the engine's tests can't load the package's own types without `golang.org/x/tools` in the core's module
- **Moving the components out of `engine` now, so unexported writes are a wall**: it's a follow-up of its own; 36 of the engine's test files drive the components from inside the package
- **Flagging only the writes in the components' actions**: a helper the action calls writes just as well; following the calls is what makes it hold
- **Refusing, at run time, a change made around `submit` while an action runs**: the loop can't tell an action's call from a command's made at the same moment without a context on every write; a check before merging catches it where it's written

## Decision: a routine's gaps are an archive of what it didn't run, opened by what happens
A routine's gaps were every occurrence of its schedule since it was turned on, outside the spans it was off, each opened as it came due and closed by a success; so the daemon kept when it was on and every span it was off, hid the latest while it could still run, and started afresh, reading history again, when its schedule, window or stream changed. Now an entry exists only for an occurrence it didn't run, in an archive of its own (`gaps/<name>/`): the clock opens one for each occurrence it passed over without handing it on (the computer asleep, the daemon stopped), a run that doesn't succeed opens its occurrence's, and a backfill opens its times. A success or a dismissal closes one, which stays on disk, so the runs can say which were dismissed, until the hourly prune drops it past its window. Memory keeps the open ones and those a catch-up took; a catch-up's progress is marked on the gaps it took, so it's saved with them and goes on after a restart. What the gaps follow from is what happened, so a schedule change has nothing to start afresh from, and turning runs to stand alone opens none from before.

### Rejected
- **Every occurrence opened as it comes due, a success closing it** (what it was): the latest had to be hidden while it could still run, and the spans it was off kept, for occurrences that would close a minute later
- **Starting afresh on a changed schedule**: the gaps under the old one weren't run either, and reading history again for the new one is what this ends
- **Gaps in `state.json`**: written whole after every change, a thousand per routine
- **Dropping a gap as it closes**: the runs would lose which were dismissed, and a dismissal needs a place to be kept

## Decision: the inbox is an archive, kept by age with no count
The app's notifications were one list in `state.json`, written whole after every change and capped at the newest 200 (`notifications.max-kept`), with a routine's waiting ones on its node. Now they're an archive (`notifications/`, one entry each, named by its time, which is its ID), which the inbox holds: memory keeps the last 7 days' (what the app events replay), and every one waiting or not yet delivered, and the hourly prune drops on disk what's past `notifications.retention-days` and doesn't wait. A full list reads the disk; delivering and acknowledging read memory. A routine's node still says when it can ask for no more, counting its waiting in the inbox.

### Rejected
- **Keeping the cap of 200**: it was there because the list was written whole; an archive writes one file per change, so the age is the only bound needed
- **The waiting ones on their routine's node**: two places for one kind of thing, and a migration's worth of moving between them when a routine is renamed or deleted
- **Replaying a remote's whole set from disk**: every connection would read a month of files; the replay is what the remote holds in memory, its last 7 days and every one waiting or not yet delivered

Since "the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told", the archive is the tool's, and a routine keeps the IDs of its notifications that wait; memory keeps every one that asked to wait while the routine still has its ID, and besides until the retention drops it.

## Decision: a notification keeps its ID across an upgrade
A notification's ID is how everything that follows a core knows it: a desktop keeps its own delivery time by it, a relay remembers by it which it has pushed, and a frontend marks one delivered, opens it and acknowledges it by it. 8.5.0 moved each notification an earlier version kept into the archive under a new ID, its time. A follower or relay whose session began before the daemon restarted (`serve` outlives the daemon it asks), or that connected to the new `serve` while the earlier daemon still answered, was then sent each of them as new, so a server's whole kept history popped up again on my phone and desktop; and a frontend that marked one delivered by the ID it had read marked nothing. Now the move keeps the ID: the migration refiles each under the name it had (`Archive.Refile`, which only a migration calls, so a new entry is still always named by its time), and the archive reads a former ID (`20261207T055448-` and 16 hex digits: the UTC second it was made, then random; nothing looser) as its time, as it reads a run's former name in local time. One whose ID isn't of that form, which no release wrote, is left where it was and shown, as any item a migration can't move.

### Rejected
- **`serve` replaying again when the daemon behind it restarts**: a `serve` an earlier version started can't change, and the relay's sessions are those; and a replay under new IDs still reads to the relay as notifications it missed
- **A follower taking a heard notification older than its replay as delivered**: a relay on an earlier version still pushes them, and every follower would carry a guard for one migration's renaming
- **Two IDs, the archive's and the one followers know**: two names for one thing, everywhere a notification is named

## Decision: the dispatcher lets a run through on facts, and counts its rate from the runs' archive
Letting an automation's run through was its hook's own action: the hook was handed the due, admitted it with a limiter it kept in memory (`dispatch.Limiter`, seeded from history at its first event, written outside the loop), recorded the run as it went and measured the plan's usage itself; a catch-up was a state reactor (`catch up <name>`) running each gap as a request back to the daemon. Now the dispatcher's side lets a run through (`graph.letThrough`), and only from facts: whether it's paused, its staleness, its trust, and its rate, counted in one state change (`rated`) from the entries its runs' archive keeps for the last hour, which are marked `counted` when the rate counts them (a run let through, an event dropped for its rate or for the runs waiting). Counting under the loop's lock is what stops two runs let through together from each missing the other, so the run let through gets its entry in the same change, as running. The usage limit is the `check plan usage` reading as the sensor last wrote it, at most a tick behind, and letting a run through never reaches outside for it (nor does planning a catch-up, which warns from the same reading); what the sensor reads it for now includes when the plan's usage file and the newest spend changed, so a run's spend is seen by the next, and the plan's usage file is written only when it's fetched. The automation's hook only carries the occurrence out: it may submit changes to its own run's entry (`runChanged`) and notifications, and the dispatcher's side records the rest and answers whoever asked. A catch-up is the dispatcher handing an automation the oldest gap it took, on each pass, while none is in flight; its end is a fact on the automation, and a reporter tells it.

### Rejected
- **The limiter kept, written through the loop**: a second count of what the archive already holds, and still empty after a restart for what didn't start
- **Counting the archive outside the loop**: two runs let through at once both see room under the rate
- **Recording the run let through as queued until its turn**: every run would show queued for a moment; one that has to wait for its apps shows it then
- **The run's result handed back outside `submit`**: the action's changes to its entry would be the one thing an action does without the loop
- **Reading the usage afresh as a run is let through**: the dispatcher reaching the outside, which only sensors and actuators do, so that the check is never a tick stale; the limit doesn't need to be exact
- **The catch-up reactor kept**: a hook the app owns asking the daemon for runs, its own failure a second record of what the gaps' runs already say
- **Telling a catch-up's end from the last tree a reporter saw**: a reporter remembers nothing; it hears every status event in order instead, and the end stays in the status until the daemon stops

## Decision: a file is read raw through one cache, which keeps what is parsed from it until it changes
A stream's or an app's definition was parsed as the installations were loaded and kept on its node, with its approval and its edges, so the node held a copy of my file that every load replaced, and a load parsed every file again. Now a stream, an app and an automation are `UserDefined`: each embeds `Installed` (its store, its name, its trust) and keeps nothing its file says. What it is, what it needs and whether it's approved are worked out each time they're asked, from its file read raw through the app's one cache (`files.Cache`: a file's text and checksum, a program's checksum, a folder's listing) and parsed by its kind's parser, beside its type (`streams.Parse`, `apps.Parse`, `plugins.ReadManifest`). The sensor `notice the files that changed` hears `watch the installations` and drops the files it names from the cache, and changes their nodes and the app; the controller `hold what the files need` hears the app and holds what the files name, forgetting what they no longer do. The config file is read the same way: the settings (`settings.Store` given the cache as its reader), the plugins (`plugins.ListOf`), the remotes and the config node's own problem are parsed from it on each ask, so a `Plugin` and a remote hold only what reaching them found, and the controller holds the nodes the file names and what they need. A command reads through a cache of its own, which starts empty, and the engine drops it whole after it writes. An automation is read the same way, one file by its name (`automations.Read`, the cache listing its folders): its definition, its run config, its edges, its trigger and its action are worked out on each ask, and its node keeps only facts (its runs, gaps, pauses, and the ping ID the controller reads from the keychain).

What's parsed is kept in the cache beside the files it read (`files.Parsed`), and dropped with them. A parse is kept under the file or folder it reads (the config's under `config.yaml`, an automation's under the automations folder, a stream's or an app's under its own folder, and an automation's definition with its run config, which reads the config's settings and plugins too, under the data folder): dropping any file at or below that path, or a folder above it, drops the parse, and a parse that a drop overtook isn't kept. So nothing is told when a parse is stale, since the drop that drops the text drops the parse, and nothing on a node holds it. A parse runs once per change of its file however often it's asked, which matters because a status walk asks hundreds of times: with every ask parsing, a daemon with a realistic config (3 MCP servers, 2 apps, 3 streams, 20 automations) idled at ten times `main`'s CPU, most of it parsing YAML and collecting its garbage. What a parse may read is only what's below the path it's kept under, and what it gives is shared by everyone who asks, so nothing changes what it's given.

### Rejected
- **Parsing on every ask, keeping nothing**: the same parse worked out hundreds of times a walk, for a file that changes a few times a day
- **The definition kept on the node, replaced on each change**: a copy of the file that has to be told when it's stale, and every file parsed on each change
- **A cache that checks each file's modification time when asked**: a stat on every ask, when the watch already says what changed
- **Holding what the files name in the sensor**: a sensor reads the outside; what the graph holds follows from what was read, which is a controller's

## Decision: a judgement is one ask, and the status streams take it
With every file parsed on each ask, a judgement asked each automation's definition about ten times (its edges, whether it's on, whether it stands alone, its prompt, its problems, its row), and each time it parsed the automation's file and `config.yaml` for its settings, and parsed `config.yaml` twice more for every dependency it looked up. And each change was judged three times: once for the kept status, and again for the status stream and the app's events, which follow `all` detail. A profile of a quiet daemon with 20 automations put two thirds of its time there. Now a judgement is one ask, and so is the daemon's plan of what's due: what a walk parses (each installation, each automation's definition with its run config, the config's plugins and its settings) the cache keeps beside the files it read until one of them changes (`files.Parsed`, see [[#Decision: a file is read raw through one cache, which keeps what is parsed from it until it changes]]), so asking again costs nothing, and the status tree asks each node what's below it once, as it already asked its problems. The plan assesses every automation in one tree, one moment, where it took a tree for each. One judgement gives the whole status and the app's own in `problems` and `all` detail, and a viewer of either takes the judged one, so the streams don't judge again. The cache changes only when the loop applies a change to the files, so a judgement in the loop still reads one moment.

### Rejected
- **A scope kept for one walk, every read wrapped in it** (`walkReads`, opened by `loop.judged` and `graph.plan`): with the parse kept beside its file it saved nothing a measurement could tell apart (a quiet daemon's idle use 0.25% of a core without it against 0.27% with it, and `main`'s 0.15%, with a realistic config), and it was one more thing each read had to go through, and one more lifetime to reason about
- **Passing what a walk read down through every question a node answers**: a parameter on every predicate a node asks of another (`enabled`, `standsAlone`, its edges), for what one scope gives them all
- **Each stream judging its own detail**: three walks of the same graph for one change, with nothing different between them but the nodes' list

Since "`status` is the tree, and nothing else", one judgement keeps two snapshots of the tree, the whole and the app's own, and every level of `status` is cut from them.

## Decision: writing a file is the daemon's, a typed definition the loop has the thing write
`automations create|update`, `streams add|update` and `apps add|update` wrote my files in the command's own process, under the edit lock, and then told the daemon, which dropped its whole cache and read everything again. So the daemon wasn't the one writer, and with the daemon down a command still changed things nothing was watching. Now the command reads what I pointed at, in my own session, and sends what I named: the name, my file's text and where it was (or the prompt's text), and whether it replaces. A program, a stream or an app is a folder: the command first copies the executables the file names into a hidden folder beside where they go, since bulk bytes stay out of the loop, and does so only while a daemon runs, so with none it leaves nothing behind. The daemon does the rest. It parses the text into the kind's typed definition and checks it as before, and takes a staged folder only from inside the kind's own folder, named for the thing, so a request can't have it move or delete anything else. One mutation, `defined`, carries the definition: the loop has the thing write it (`Installed.Define`, through its kind's `Write`), turns a new one off in the same change, and puts the written text in the cache, so nothing is dropped wholesale and any read after `submit` returns sees it. What's written is the text the definition was parsed from, which is what I wrote. A write is refused if the file changed on disk since the daemon read it, so a hand edit made in the moment before isn't overwritten unseen. With the daemon down the command says so and does nothing.

The files sensor takes a file the cache already holds as no change: the app's own write is in the cache before the watch sees it, so it doesn't come back as one. That holds for a folder too: as the loop moves one into place it records each file's checksum and the folder's list, so the executables it copied, and one an update left out, aren't changes either.

`config.yaml` goes the same way. `settings set|reset`, `pause`, `resume`, `remotes add|remove` and `plugins add|remove` each send a mutation, or an action whose slow part (a plugin's trial) runs outside the loop and ends in one, a plugin's folder copied beside where it goes by the command, as a program's executables are; the mutation writes the file through its own package (`settings`, `config`, `plugins`), which keeps what I wrote around it, and puts the new text in the cache. A config mutation reads the file again as it applies, so it has nothing to be refused for: it changes one key or one entry on what's there. A change to the file wakes the controller `hold what the files need`, and is answered once it has run, so `remotes list` right after `remotes add` has the remote.

Templates go the same way: `templates install`, `override` and `skip` send the template's ID, the name and the values to the daemon, which builds outside the loop and writes through it, install records included. With no command writing in its own process, `edit.lock` and `LoadForEdit` are gone: the loop is the one place edits are ordered, and the check that a newer version migrated the data is the daemon's, which won't start.

Deleting is one mutation too, `deleted`: the files, the settings, the install record, the trust and the memories go in one change, after the check that nothing depends on it, and the answer says which part didn't. The secrets are the one part outside the app's files and memory: the mutation puts their keys on the keychain's list, and the keychain's actuator deletes them. The delete's change wakes it, and the delete is answered once it has run (as any change is answered once what it woke has run), so a thing added again under the name doesn't find the old one's secrets. As an actuator it submits nothing: the list is what the keychain should lack, and a name's keys stay on it until the controller `hold what the files need` holds a thing of that name again, which takes them off, so a key the keychain refused once is deleted on a later run. That it's the controller, and not the daemon's write of a thing, is what keeps a thing I made again by hand: a delete of something else would otherwise delete its new secrets.

### Rejected
- **Handing the loop the file's bytes**: the action would see a file change, not a definition, and the thing would have nothing to say about how it's written
- **Re-encoding the definition's fields**: it would lose my comments, my order and whatever I wrote that the app doesn't read
- **Writing in the command and telling the daemon**: two writers, and a change made with the daemon down
- **Applying the mutation in the command when the daemon is down**: a second loop, and a graph built in a command
- **The daemon reading my file or folder from the path I gave**: started at login, it isn't the terminal I typed the command in, and macOS may refuse it (or ask me) a file in `~/Documents`, `~/Desktop` or `~/Downloads` that the command could read. The rule that the action hands the loop a typed definition is about the mutation, not the request
- **Sending a folder's files in the request**: a plugin's folder can be large, and the daemon would write them out again; the command copies them beside where they go, and the daemon only moves them
- **Comparing modification times to tell the app's own write**: a touch with no change would still wake everything; comparing with what the cache holds says whether anything changed
- **Deleting the secrets inside the mutation**: a call to the keychain under the loop's lock, which can wait on a macOS prompt
- **Leaving the secrets to the actuator alone, answering first**: a thing added again at once would find the old one's ping address and secrets
- **The daemon's write of a thing taking its keys off the list**: a thing I made again by hand never came off it, so deleting anything else deleted its new secrets

## Decision: a change is answered once what it woke has run
A command's change had the loop run hooks by hand before it answered: one that wrote files ran `hold what the files need` (`filesWrite`), a delete ran `forget deleted secrets` (`thenRun`), and a delete and a setting gave their result through an interface of their own (`resulting`). The hook ran twice, once by hand and once as what the change woke, and running it by hand was handing a hook an action outside its trigger. Now the loop answers every change the same way: it applies it, the change wakes what hears the nodes it changed, and the answer waits for those runs to end, so whatever the command asks next sees what they did (the nodes a new file needs held, a deleted thing's secrets gone). Their failures are their own problems, not the change's. The answer is the mutation, with whatever it set as it applied (a delete's path and what it left behind, a setting's new state), as any other mutation's result is a field it sets. A change isn't held to a question's 10 seconds: what it woke may be slow (a keychain that asks me on macOS), and the change is made by then, so it waits as long as the command does.

### Rejected
- **Running the hook by hand from the mutation** (what it did): each kind of follow-up needed an interface and a callback on the loop, and the hook ran twice
- **Answering as soon as it's applied**: `remotes list` right after `remotes add` wouldn't have the remote, and a thing added again at once would find the old one's secrets
- **Giving up after 10 seconds**: a slow follow-up was reported as a daemon that didn't answer, after the change was made

## Decision: the one controller only decides, and what it did besides is a sensor's, an actuator's or the daemon's own
`hold what the files need` read the files outside the loop and submitted the list it read, so a change applied between its read and its submission (a thing just added) could be undone by it until it ran again; and it also stopped the daemon on data a newer version converted, read the keychain for each ping address and made the missing ones, ran the conversions of what an earlier version left, and wrote the install records of things matched to their templates. A controller reads memory and writes memory, nothing else. Now its one mutation, `holding`, reads the files through the cache as the loop applies it: it says "hold what the files name", applied to memory as it stands, never a list from before. The rest went where its kind says. A ping address is read by the sensor `read the ping addresses`, which ticks with the daemon's loop and reaches the keychain only for an automation on `pings` with no address in memory; one the keychain lacks is made by the keychain's actuator, now `keep the keychain in line` (the keychain holds every ping address and none of a deleted thing's secrets), and read at the next tick, which the reading's change makes at once. Matching what I installed by hand to its template is the sensor `match what's installed to its templates`, on the watch. Conversions run as the daemon loads, when it starts. Newer data is found by the daemon's own loop, which already refuses it at start: it stops as it would when asked and exits with the error, for its service manager to start it again.

### Rejected
- **The controller choosing a ping address, an actuator storing it**: it can't know whether the keychain already has one without reading the keychain
- **Reading the address as the automation's node is restored**: a keychain call under the graph's lock, and one that fails is never read again
- **Matching on the clock**: work at every tick for what changes only with a file
- **Converting on every reload**: a conversion writes files and memory, which no kind of component does; what one leaves waits for the next start, or the next command
- **An actuator that stops the daemon on newer data**: the daemon's loop carries the graph, and already refuses newer data as it starts

## Decision: a config file that doesn't load stops nothing, and is said once
A key in `config.yaml` this version doesn't know (a newer version's, an update's setting) made `engine.Load` fail, so the daemon refused to start and every command, `settings` and `doctor` among them, answered with the same error: the app was bricked by one line. A bad setting's value made every sensor that reads a setting fail with the config's error, each a problem of its own beside the config's. Now the app loads whatever the file says: the config node says what's wrong, as an `error`; a setting falls back to its default, alone when its value is the bad part; and what reads a setting gets the one in effect, never the config's error.

### Rejected
- **Ignoring a key this version doesn't know**: a typo in a key I wrote would be dropped without a word
- **Keeping what the file said last**: what's in effect would be what isn't written anywhere, and a restart would lose it
- **The sensor's failure naming the config**: the same thing said once per sensor, each a problem to clear

## Decision: tests run the daemon, and production has one way to run the graph
An `App` could keep the objects itself, with no daemon (`App.OwnState`), only for tests: the loop had stand-ins for reading the files again and for what follows a change, four commands branched on whether their `App` held the graph, and `App.Run`, `Ran`, `Notify`, `Archive` and `TickClock` let a test run, record or tick past the dispatcher. Most tests went that way, so they never crossed the socket, and the shared graph hid a real bug: an upgraded daemon lost the app-events stream's cursor. Now a command always asks the daemon, and a test that needs one runs a real daemon in its own process (`enginetest.Daemon`): it arranges what it needs first (files, saved runs, the backend and transport it swaps in), then starts the daemon, so nothing a running daemon reads is swapped under it. What only a stopped daemon can arrange (a saved run, gap or notification) is written with it stopped, and it's started again. The engine's own unit tests, which tick a fake clock, keep a small harness of their own in test code (`withGraph`), since a live daemon's clock would fight theirs. A remote's followed state is the one seam left in production (`App.ChangeFollowed`): following a remote for real needs a second daemon reached through `serve`, and an unreachable one's last rows can't be made without it.

### Rejected
- **The daemon-less graph, kept for speed**: a second way for every command to behave, and tests that pass on a path no person ever takes
- **Making the swapped globals safe to change under a running daemon**: no race, but a run in flight could still see the swap; starting the daemon after them says the order outright

## Decision: setup reads what it lists before it answers
Setup is asked right after it sets something (the backend, the API's URL), and after I fixed something outside (a sign-in in another terminal), but the backend, the sign-ins, the permissions and the data folder are sensors' readings, up to a minute old: setup listed a problem a setting had just fixed, then offered a fix that reset it. Now setup is something the daemon does: it reads them again, as `changed` does, and then answers, as the usage question reads the plan's usage first.

### Rejected
- **A setting's change waking the backend's sensor**: a sensor is woken only by the outside, and a setting the app writes isn't news to it
- **The CLI asking for `changed` after each setting setup sets**: only the terminal's setup would be fresh, and a fix made outside would still wait a minute
- **Every sensor, as `status --check` runs them**: it connects to every server, for problems setup doesn't list

## Decision: an automation with a run going isn't deleted
Deleting an automation while a run of it was going, or waiting its turn, left that run's record `running` or `queued` for good: the run ended after its node was gone, so its end had nowhere to be recorded. One made again under the same name then showed the old run as its last, and waited behind it. Now a delete is refused while the automation has a run going or waiting, or is catching up, and says to stop it first (`stop <name>`); its view doesn't offer `delete` while it offers `stop`. The check is part of the delete's mutation, as the dependents' check is, and a run's record is filed by a mutation as it's let through, so the loop applies one or the other first and no run slips in between. A run still in the dispatcher with no record yet isn't counted: once the automation is gone, it's dropped on its turn and records nothing.

### Rejected
- **Deleting stops it first**: a delete that also stops what I may not have noticed was running; stopping is a step I take, and see
- **Closing the record as the automation is deleted**: the run goes on, and its end finds nothing to record it on
- **The same refusal for streams, apps and plugins**: their work leaves no record that waits on them; what depends on them is the dependents' check

## Decision: one stream for changes to the state, and what wakes a component is checked as it's made
Each node had a stream of its own, `changes to <key>`, which the loop named for every node a submission changed and a controller or an actuator heard by name. Now there is one, `state changes`, a stream the app has with no node of its own (it would hold nothing, have nothing below it and be named by nothing), with the loop its only source: each node a submission changed is one event, the node's key its type, and a component that hears the state hears that stream with its node as the event (or any event, as one that keeps the whole state does). The trigger stays a stream and an event. No automation hears it, so a node's key isn't something a person's file names, and stays free to change. A mutation names every node whose fact or file it changed (what its `apply` returns), so what hears a node hears every change to it; a log's new entry (a run, a gap, a spend, a notice) names none. What wakes a component is what it reads, so it's one of its kind's ins (`Flow.In`), with no table of its own: an outside stream is the outside; a change on `state changes` and the clock are the state (the clock is part of the app's state); the status is the status. Each trigger says which in it is, and the constructor refuses one its kind doesn't read, so a component on the wrong trigger fails as the graph is built, which every test does. A component that reads nothing outside is a controller, not a sensor: `prune history`, which reads only the app's own logs and settings, is one. Bookkeeping (a clock tick, a stream read on without a new error, an expected event heard, the streams that run) names its nodes, so whatever keeps them hears it, but isn't judged and wakes no pass: the status can't show it, and judging after each of a busy stream's events would cost the most for the least.

With it, the component that broke the rule came in line. `ask for the <permission> permission` was run by hand from the socket, which then wrote that the OS was asked, since hearing its permission would wake it on every check and only writing "asked" would stop it asking twice. Now the request is a node of its own that the permission brings (`permission request:<permission>`), changed only by a request, so the actuator hears it and asks once per request; the socket's answer waits for it as any change's does, then runs `check a permission asked for` and answers with what it read. `check the backend as the files change` stays a sensor woken by the app's node, as a sensor reads the state as well as the outside, so a `config.yaml` mended by hand shows within seconds.

### Rejected
- **A stream per node**: a name per node for what is one source, and a name made from a key that a person's file could come to depend on
- **Events typed by the mutation that made them**: what hears a node would hear one kind of change to it, and every mutation's kind would become a name something depends on
- **The permission's actuator remembering which request it asked for**: a hook holds no state of its own, and a run that leaves no record can't be the memory
- **The backend's sensor hearing the file watcher**: it can run before the change that drops the stale file is applied, and read the old one
- **Checking the trigger when the component runs**: a mistake found only when the event comes, where the constructor finds it as the graph is built
- **A rule of its own for what wakes each kind**: a second table beside `Flow.In`, which already says what each kind reads, and being woken by something is reading it
- **`notice the files that changed` reading the backend once its change is applied**: one sensor doing another's reading, when the backend's own sensor can hear the change

## Decision: `state.json` is a copy an actuator keeps in line, at most once a second
The loop saved `state.json` itself, after each change that changed what's saved, under the change's own run: a busy stream wrote it ten times a second, a failed save was a problem on a node of its own (`state`), and the file was the one piece of the state that something in the loop wrote outside a mutation. Now it's a copy kept outside the state, as the keychain is: what it holds lives in memory, on the nodes, and nothing reads it but the daemon as it starts. The actuator `keep state.json in line`, which `state` brings, hears every change on `state changes`; a change is only a wake-up, so it reads every saved fact as memory stands then (under the loop's lock, so never half a submission) and writes the whole file at once when that differs from what it last wrote. It writes at most once a second, with no fast lane for any fact: a run within the second asks to be run again when the second is up, and a change that comes first runs in its place. The price, accepted: a hard kill loses up to the last second, a stream's cursor included. At a clean stop the daemon runs it once more, and then it writes whether or not anything differs, so a file deleted while the daemon ran comes back. A failed write is its failed run, said and told once like any actuator's, and it asks to be run again a minute later. The conversions of what an earlier version left run as the daemon loads, before the actuator runs, and write the file themselves, since each removes what it moved from only once the file holds it.

### Rejected
- **Saving in the loop, shared by the changes that come while one is written**: the loop would do an actuator's work, and every busy stream's event would still rewrite the file
- **A fast lane for trust and deletions**: a second path for some facts, where the second's wait is the price for all of them
- **Reading the file back to see whether it changed**: the file is the outside; the actuator compares with what it wrote, and nothing watches the file
- **The conversions leaving the write to the actuator**: a conversion that removes the old file before the new one is written would lose it to a crash

## Decision: a stream's seen IDs are an archive, not part of its reading
A stream's reading in `state.json` held the IDs it had printed in the last week, up to 5000, so that each event is handed on once. Every event a busy stream printed changed that list, so the whole of it went into each save of `state.json`, a file the size of the list times every stream, written once a second while the stream prints. The list is a log of what came, not the stream's state: it grows with each event and is only ever looked up and trimmed. So it's an archive (`seen/<stream>/`, `streams.Seen`), one entry per new event, written once as the event comes; the stream keeps the newest 5000 in memory, an ID counts as seen for 7 days, and the hourly prune drops the entries past either. Removing the stream removes its archive. Whether a stream remembers is whether it has an archive: an installed stream and a built-in one (`app-events`, which prints again the hour before its cursor for the runner to drop, and `pings`) have one, and the app's own streams, whose IDs never come twice, have none (the zero `streams.Seen`), so every event they print is new. A `state.json` that still holds a list is converted once, as the daemon loads, into the stream's archive.

### Rejected
- **One file per stream holding the whole list**: the same rewrite of every ID for each event, moved from one file to another
- **Keeping the list in `state.json` and saving it less often**: the saver's once a second is what every fact gets; a list that big makes each save cost the size of the list
- **A flag on a stream whose IDs never repeat, the rest given an archive in memory for the one read**: the flag said again what having no archive says, and the built-in streams, given one in memory, forgot across a restart what `app-events` relies on the runner to remember

## Decision: what takes two nodes to judge, the walk combines from what the nodes below offer
A few judgements need facts from two nodes: whether a prompt's tools are among those its plugins offer (and none is offered by two of them, and none it writes with is read-only), whether an event type an automation listens for is one its stream declares, whether a stream needs an app running that isn't (and whether its failure is only an app held closed under it), and the fix for a remote that can't be reached, which names a missing SSH agent. Each was judged by a node reaching into another: a prompt looked its plugins up in the graph, an automation read its stream's file, a stream read the holds on its apps and an app looked for the streams above it. A node that reads another judges from facts it doesn't own, can't be judged alone, and hides the dependency from the walk.

So a node that has something to say to the nodes above it offers it (`statustree.Offerer`: a plugin its tools once read, a stream the events it declares, an app whether it's closed and who holds it, the SSH agent what's missing), and a node whose judgement needs what's below it is a `statustree.Combiner`: the walk hands it what the nodes directly below it offer, and it judges from that and its own file. It never sees a node, only offers, and only from the nodes its own edges reach. The walk asks once per node per tree, as it asks for problems. An automation's combined problems are its own as much as its file's: an error among them stops it from running, so a prompt that lists a tool none of its plugins offers waits, rather than starting a run that fails on it. That the app a stream needs isn't running is the stream's problem now, said with the stream's name, so two streams needing it say it once each.

Since "a remote that can't be reached says why, and the SSH agent is no node", a remote's fix is no longer combined: the agent is no node, and a remote refused for want of one says so in its own fix.

### Rejected
- **Copying each plugin's tools onto the automations that use it**: two copies of one fact, kept in line by whatever changes either
- **The node reading its plugins as it's judged**: a node then judges from facts it doesn't own, and the judgement depends on nodes the walk doesn't know it read
- **The walk matching tools, events and holds itself**: it would know every kind of node it combines; it hands offers over and knows none
- **The plugin judging the tools asked of it**: a bare tool name is matched across all of a prompt's plugins, so one plugin can't tell whether a name is offered elsewhere too, or nowhere

## Decision: a mutation's `apply` returns what it changed
A mutation said what it did through four methods asked at three moments: whether a reading found nothing new before it was applied (`unchanged`), then `apply`, then the nodes it changed (`changed`) and whether the status can't show it (`bookkeeping`). Since `changed` came after `apply`, six mutations kept a private field that `apply` filled only for `changed` to read, four embedded a type for one flag saying whether the data folder's filing error moved, several looked up again the node `apply` had just found, and a component's run borrowed a reading's exception to be judged only when it failed or recovered. Now `apply` returns what it changed (`effect`): the nodes whose fact or file it changed, and whether the status can show it. A change is one of four: to a node the status shows (`changed(nodes...)`), to a log, which names none (`changed()`), bookkeeping, which names its nodes but can't be shown (`bookkeeping(nodes...)`), or none, which a reading that finds what its node holds returns, as a component's run that neither fails nor follows a failure does. The loop tells `state changes` of every node a submission names, and judges, which wakes a pass, only when the status can show something in it, so a run that changes nothing still plans nothing. A mutation that fails partway returns what it changed before it failed, which is told and judged like any change, and one applied inside another (a deletion forgetting what it held, turning an automation on) adds what it changed to the outer one's.

### Rejected
- **Keeping `changed` beside `apply`**: two methods that must agree about one act, and the second learns what happened only from what the first left in a field
- **The loop comparing the state before and after**: it would copy or hash the whole graph for every submission, for what the mutation already knows
- **Every change naming a node, a log's entry its owner's**: whatever keeps that node would wake for every run's entry, the saver among them, for what isn't in the copy

## Decision: the tool `notify_me` keeps the notifications, what waits is on what asked, and the reporter keeps what it told
The app's notifications were kept by a node of their own below the app, the inbox: their archive, which problems they had told open, and what waited, each notification carrying when it was acknowledged. So one node held what belonged to three: what a routine asked to wait was judged on the inbox as much as on the routine, what `notify of status changes` had told was the inbox's memory and not the reporter's, and the notifications permission hung below a node nothing used. Now the tool `notify_me`, one of the app's own tools and a node of its own (`tool:notify_me`), keeps the notifications, and its only problem is one it couldn't save; the notifications permission is always below it, and it is below what uses it, by an ordinary edge: a prompt that lists the tool, and `notify of status changes` while failure notifications are on. So it still hangs off the app, through that reporter, and the permission reaches the app only that way, never through a routine I've paused. A program's `$PA_NOTIFY`, `tell how catch-ups ended` and `tell of updates` file into it without depending on it, as they filed into the inbox without its permission: depending on it would make the permission a need of every program, and of the app with failure notifications off. What waits is a fact on what asked: a routine keeps the IDs of its notifications that wait (`waitingNotices`; any node that keeps them is a `keepsWaitingNotices`, and the status and the list ask whatever is, never whether it's a routine), and the "N wait" problem and the cap of 20 are its own. A pause stops runs, it doesn't answer what already waits for me, so a routine I paused or one paused past its rate still passes up what waits on it (`PassesPause`, which the routine's `Passes` reads), and the status counts nothing no reason points at. Forgetting a routine drops what waits on it from the archive, with its gaps, as it drops whatever a forgotten node logged (`keepsLogs`). The price, accepted: what waits is a fact, saved up to a second after the notification is filed, so a hard kill between the two leaves the notification reading as acknowledged: the last second a hard kill may lose of any fact ("`state.json` is a copy an actuator keeps in line, at most once a second"). A notification is what was sent, and no longer says when it was acknowledged: whoever lists joins the archive with what waits, and one is acknowledged when it asked to wait and no longer does. `notify of status changes` keeps the nodes it told turned red on its own node and tells only the difference from the tree it hears; the loop changes that as it takes the notification, handing it to whatever keeps what it told (`keepsWhatItTold`), so the reporter writes nothing itself and filing a notification knows no reporter. What a core publishes to its followers and the relay is the listed form, with `waiting`, so the serve protocol is 7.

### Rejected
- **The inbox kept as a node**: a node with three owners' facts, judged for each, and a permission below it that no one asked for
- **The tool below the app, with the permission below it while something reaches it**: the tool worked out its own edge by walking the graph, and a routine I'd paused reached the permission through the app
- **Every writer depending on the tool**: a program can't say whether it will notify, so every program, and the app through its other reporters, would need the notifications permission
- **What waits as a problem's kind (`Waits`), which the walk let past every pause**: the problem said what it was, not what it does; only a routine's pause has to let it through, so its `Passes` does
- **A pause hiding what waits, as it hides the routine's other problems**: the status would count notifications waiting with no reason saying where; before, the inbox showed them whatever the routine did
- **What waits as fields on the routine**: every node that may one day ask would grow them; a type of its own behind an interface is one thing any node can hold
- **The notifications that wait moved onto their routine** (what "the inbox is an archive" rejected): two places for one kind of thing; the routine keeps only IDs, so the notification stays in one archive, and deleting a routine drops the ones that waited on it, with nothing to move
- **Keeping what waited on a routine deleted**: with no routine to wait on, it would read as acknowledged, which nobody did
- **Keeping `acknowledgedAt` on the notification**: a second record of what the routine's waiting already says, and the two could disagree; knowing when would take each node keeping the IDs it was told were acknowledged, with their times, until the retention drops them
- **The loop dropping a red notification for a problem already open**: the reporter would depend on another node's memory to know what it said
- **Publishing on protocol 6, with the notification as it is and what waits beside it**: a follower on an older version would read every notification that ever asked to wait as still waiting, since none says when it was acknowledged any more

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", the routine marks what waits on it `PassesPause` while it's off, and the walk lets through only what's marked; `Passes` went.

## Decision: a node's verdict is what it passes up of its own, and only what will pass is held
A paused routine's row was `none`, "Paused", from what it passes up, while its node was `attention` or `error`, from all of its own problems, so the graph drew a yellow node under a green app. Its node was held too, and held meant two things: a verdict that will pass (a run going, the daemon still gathering) and one that lasts until I act (my pause). The app's events hold a change of health back while a held node's health differs from the one they last told from, and a pause doesn't pass: pausing a routine whose last run failed silenced every `status` event until I resumed it. Now a node's health is that of the problems of its own it passes up, by the rule every verdict follows, so a routine I paused has its row's health, all its problems still listed on it, and an automation is held only while its run is going and not stuck, or queued: a stuck run won't pass, so it's told. A pause needs no hold: what a paused routine doesn't pass up is among no reasons, so it isn't told red, and what it does pass up is what waits on me; pausing and resuming are each a log line, as turning the last automation off is. A stream I paused is the case this leaves open: its pause is a problem of the hooks that hear it (see "a problem lives on the broken thing"), so its node is red, and it stays held so that isn't told, a hold that lasts until I resume it, during which the app's events tell no change of health.

### Rejected
- **A node's health from all of its own problems, a paused routine held** (what it was): one thing with two verdicts, and a hold that never ends
- **The app's events passing over a held node that's paused**: they would have to know why a node is held

Since "a stream I pause is off, and what hears it is red", nothing is held for a pause. Since "a node shows its status, and its own problems are its verdict", a node's health is its status, and what it passes up of its own is no longer a colour of its own.

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", held is that a node's own activity isn't idling.

## Decision: a stream I pause is off, and what hears it is red
A stream I paused had a problem of its own, "is paused", which blocked: its node was red, the walk stopped below it, and its hooks were stopped as by anything unmet. So it was held, so that red wasn't told: a hold that lasted until I resumed it, during which the app's events told no change of health. But a pause isn't something wrong with the stream; it's a state, as a routine's is. Now a stream I pause is off: a `Passer` that passes nothing up while it isn't `On`, its own or below, so its node is grey, with whatever else is wrong still listed on it, and `status` of it says `Paused` (`runstatus.Status.Paused`, true for a head that's off, so a pause reads apart from an app with nothing on). As a routine never started does, one I've never trusted still passes up its trust, which is setup's; one trusted and since changed waits, like a routine paused afterwards, until I resume it. It offers its pause with the events it declares, and a hook on it combines that into an error of its own ("brief: its stream cal is paused", whose fix resumes it and whose click opens the stream), so the hook can't run or listen, and it, its row and the app are red: what can't work because of the pause says so, on itself. Nothing is held for a pause, so the app's events keep telling changes of health while a stream is paused. Each hook's red is told by the rules that tell anything else: pausing a stream tells each hook on it once that it turned red, and resuming tells each that it recovered; each is logged, as pausing a routine is.

### Rejected
- **The pause as the stream's problem, the stream held** (what it was): a red on a stream that isn't broken, and a hold that lasts until I act, silencing the app's events
- **A hook on a paused stream paused itself, grey**: it can't run, and grey says nothing is wrong with it
- **A field on the problem saying it isn't told (`Untold`)**: one more thing a problem says, for one case, to keep from me what the status shows
- **Holding the hooks instead of the stream**: the same hold that never ends, moved
- **The reporter recognising the problem**: it would know a kind of problem

Since replaced by "a stream I pause is red, and what hears it is red from below": the stream offers no pause, isn't a `Passer`, and a hook has no problem of its own for it.

## Decision: a node shows its status, and its own problems are its verdict
A node's health was its verdict on itself, from the problems of its own it passes up, while a row, the app's line and `status <name>`'s first line counted what's below it too. So a routine whose sign-in had expired had a red row and a green node, the app's node, with no problems of its own, was always green, and `status` of a paused routine said `error` on its first line while its row said `none`. A node's verdict on itself and its status are two things, and what's shown is the status. Now a node's health is its status: what it passes up, itself and below, by the walk a row's health already took, `none` while it's off. The status of any head follows the same rule: its health is what the head passes up, and its reasons are still its own problems and what its branch passes up, so a paused routine's first line is `none` with every problem still under it. A node's problems stay its own and nothing else, so a node with no problems of its own can show red, and a reader rebuilds the tree from the nodes and reads it, with nothing to work out. A `Passer` says whether it's on (`On`, which was `PassesBelow`: what isn't on passes nothing below it up).

Telling and logging keep to the verdict, a node's own problems, since each is about where a problem lives. A node is told red for an error of its own among the status's reasons, as before, and told recovered once it has no problem of its own and isn't off, which is what its health being `ok` used to say, so what I'm told doesn't change, and something unrelated below a node doesn't hold its recovery back. A node is logged when its own problems change, or when it turns off or on, with its status before and after, so a broken sign-in is one line and not one for every node above it. The app's events hold a change of health back while a held node's own problems differ from those they last told from, so a plugin breaking during a run is told at once and not when the run ends.

### Rejected
- **Both on every node, its status and its verdict as colours**: two colours for one node, and a reader would have to choose; the verdict is its problems, already listed on it
- **Telling and logging following the status**: every node above a broken one would log a line with nothing of its own appearing, and a node's recovery would wait on what was told on another node
- **A node's problems gathering those below it**: each problem would be said on every node above it, and the tree already says where each one lives

Since "every node gives a verdict, one with runs its activity too, and one recursion works out every node's status", a node's own problems are its `Verdict`, and whether it's on is its `Activity`'s (`Off`), not a `Passer`'s.

## Decision: a stream I pause is red, and what hears it is red from below
A stream I paused was grey, a `Passer` that passed nothing up while off, and it offered its pause to each hook that heard it, which turned it into an error of its own ("brief: its stream cal is paused"). So one pause was said once per hook, each with the same fix, pausing a stream told me once for each hook and resuming it once for each again, and a stream needed a pass-through for its trust while it had never been trusted, so setup kept listing it. Now the pause is the stream's own problem again ("the stream cal is paused", fix `streams resume cal`), an error that blocks, so no hook on it runs or listens, and each hook that's on and hears it is red from below by the walk, with nothing of its own; the app is red through them, and a paused stream nothing on listens to reddens nothing, since a stream is never directly below the app. Nothing is held for it, so the app's events keep telling changes of health, and the pause is told once, on the stream, while something on hears it, and its recovery once when I resume it. A stream paused before I ever trusted it says its trust first, as any stream whose trust is wanting does, so setup still lists it; trusting it then turns that setup step into its pause, an error that is told, so a notification follows my trusting it. A paused stream reads nothing, so it says only that, not that it was failing or that an app it needs is closed. A stream's row (`StreamView.health`) is its node's: red while paused, its summary its worst problem, with no "Paused" of its own, which would be a second wording of the problem and would stand above an untrusted stream's trust. Only an automation can now be off, so a paused head is always one, and `paused` on a status says so.

### Rejected
- **The stream grey and each hook red with a problem of its own** (what it was): one fact said on every hook that hears it, and told once for each
- **A pause as a grey problem that travels up and turns a node red only where it depends on what's below**: each edge would have to say whether it's a dependency, for one case the walk already covers

## Decision: every node gives a verdict, one with runs its activity too, and one recursion works out every node's status
A node gave its problems (`Problems()`), and three more interfaces said the rest of what it judged of itself: an automation whether it was on (`Passer.On`) and which of its problems it passed up while it wasn't (`Passer.Passes`), and whether a change in it was held (`Holder.Held`), each asked at its own moment. Every node's health was a walk of its own over everything below it, so a status at `all` walked the graph once per node, and whether the app was busy was read off its rows. Now every node gives one verdict, of itself only: its problems (`Verdict()`, on the `Node` interface, so the compiler refuses a node without one). A node with runs, an automation, also gives its activity (`Activity()`, which makes it a `RunNode`): whether it's off and whether it's idling (not while its run is going and not stuck, or queued). A steady node (the app, a stream, a sign-in, a plugin, a remote, a component) has nowhere to say either, so only something with runs can be off or busy, and the compiler holds it: the app's own components work in bursts too, but if their runs counted, every tick would change the app's status. An automation that's off passes up only what it marks as passing its pause: what waits on me (a notification to acknowledge, the setup one never started needs) and, when the app paused it past its rate, all of its own; what it judges from what's below it offers waits for it to resume. Its status is the node's verdict combined with the statuses directly below it, by one recursion that asks each node once per judgement however many paths reach it: its health, the worst of what it passes up, itself and below, else `ok` while it's on and `none` while it's off or has automations below and none of them is on; and whether it's idling, true only while it and everything below it are. A frontend pulses while its head isn't idling, so a queued run counts too. A node is held while its own activity isn't idling, not its status: a hold says that what the node judges of itself is about to change, and above a run nothing is, so what a node above it has to tell (a remote's own problems while one of its automations runs) is told at once. What reaches a node from below, for a row and for setup, is the same recursion's.

### Rejected
- **Off, idling and what passes a pause each a method any node could grow**, as `On`, `Passes` and `Held` were, each asked at a moment of its own: an activity is one answer, and the walk asks a node for it and its verdict together, once per judgement
- **Two types of verdict, a type giving one or the other** (`Verdict` or `RunVerdict`, what it was first): no one interface can ask for either, so `Node` asked for neither, and a node that gave none read as having nothing wrong. `update start` came in from another branch with only its old `Problems()`: it merged cleanly, compiled, and would never have said a word
- **Which problems pass a pause as a method of the automation's** (`Passes`): a rule the walk had to call back into, where a mark on the problem is one any consumer reads without knowing which problem it is
- **Every node's health from a walk of its own** (what it was): the same nodes walked once per node above them
- **Busy from the rows** (what it was): a second rule for what the head's idling says
- **Held while a node's status isn't idling**: everything above a run would wait on it to tell what it has to, a remote's problems mid-run among them

## Decision: a node's summary is the edge's, from the problems it carries
At `minimum` and `tree` a node says what it is in one line for the UI, and that line is words, which are the edge's. So the core gives each node the problems it would show at `all` (its own, and those that reach it from below, each naming its node), the edge picks the first whose health is the node's, own before below; else what the node says of itself while nothing's wrong (`says`: an automation's next run or "Waiting for events", a remote's node what its own core summed it up as), so forty green automations each say something of their own; else "All good", "Paused" for an automation that's off, or "No automations enabled". Then it drops what the level doesn't show. Nothing new is judged for it: it's the rule the app's summary already followed, asked of every node.

Since, a paused automation's problems list first those it passes up: its health comes from those alone, so the first problem of its health could be one it doesn't pass up, and the summary named the wrong one.

### Rejected
- **The summary worked out in the engine**, as a node's verdict says its own problems: a line of words in the engine, beside the words every other line gets in the edge
- **A summary only for nodes with problems**: a frontend would say what a fine or grey node is in words of its own, three times over
- **A mark on each problem that isn't passed up**: a field for one reader, where the order already says it

## Decision: `automations list --watch` lists again after a judgement, at most once a second
A frontend that stops reading the rows from `status` follows them in `automations list --watch`. The rows are the list's, as it prints them with `--json`, built in the CLI from what the daemon answers; the daemon knows when they may have changed, since every change is judged. So the CLI asks the daemon to say each judgement (`judged` on its socket, a `ping` each time) and lists again after one, printing the list only when it differs from the last. Judgements that come while it's listing, or within a second of the last listing, share the next: the first change after a quiet second shows at once, and in a burst a row is up to a second behind.

Since, a listing is shared so, where each judgement had its own. With 44 automations and eight runs a second, following the list and the status took the daemon from 31 CPU-seconds to 63 over two and a half minutes, and the watchers from 1 to 18; shared, 35 and 3.

Since, a list that can't be had is printed empty: with the daemon gone nothing pinged, so the menu went on showing the last rows, one pulsing as running among them, beside a status that said the daemon isn't running. `serve` publishes its lists by the same rule, so a remote whose daemon stopped has no rows here either; one that can't be reached at all still has its last ones, since nobody there said otherwise.

### Rejected
- **The daemon sending the rows**: the list's views and words in the daemon, or a second shape of the rows to keep in step with the list's
- **Listing again at each judgement** (what it was): in a burst, many lists a second of which only the newest is worth showing
- **Listing again on a timer, whatever the daemon says**: a list asked for while nothing changed, and a change after a quiet spell seen up to a poll late, where now it's seen at once
- **The command ending while the daemon is down**: each frontend would need a rule of its own for a list that ended
- **A time the rows hold until, as a status has**: a second heartbeat for each frontend to judge, when the list can say it itself

## Decision: the core's own readers hear a snapshot of the tree
The notifier, the log, the catch-up and update notices and the app's events read `status` at `all` as their picture of the app: its flat list of reasons, its rows, its `held` and its update notice, the very parts leaving `status`. Now they hear a snapshot of their own (`runstatus.Snapshot`): the tree's nodes, the head first, each with its status and whether it's held, the automations' rows and the update just installed. What reaches the app is read off the head (its own problems and those that reach it from below), where the reasons were a second list of the same. The tree makes it as it judges (`Tree.Snapshot`), and the daemon keeps it beside its judgement: the nodes with `held` and `notifies`, which `status` doesn't publish, the rows from what shows them, and the update from the node that knows it. `status` at any level is cut from the kept snapshot.

Since, a snapshot is the status itself, with the keys of the nodes that are held and of those nothing is told of beside it (`held`, `untold`): it had nodes of its own, a published node with two marks more, which `status` was copied from one by one. A remote's rows aren't in it: its core tells how its own catch-ups ended, and its notice comes here, so telling it from the rows as well said it twice.

### Rejected
- **The readers going on reading `status`**: every part they need but the nodes is leaving it, and `held` is the readers' own: a frontend blinks on `idling`, which is a node's and everything below it
- **The reasons kept as the readers' list of what reaches the app**: the head already carries them, in its two bags

## Decision: a server publishes its tree, and its automations only in its rows
A server published its status at `problems`: its rows, a flat list of reasons and its health, beside its rows as `automations list` prints them. A follower took the server's automations from the status and the rest of each row from the list, the CLI putting the status's entry over the list's, so a row had two sources sent a moment apart. Now `serve` publishes its tree at `all`, worded as `status --detail all` prints it, so a follower reads the server's health and what reaches its head off its head node, and takes its automations only from the `rows` it publishes, as they print, `running` and all, listed again after each of its daemon's judgements (`remote.Server.Judgements`), as `automations list --watch` lists them. A follower before this reads reasons and rows from the status, so the protocol is 8: a peer on 7 is incompatible until it updates, as with every change of the protocol.

Since "`automations list --watch` lists again after a judgement, at most once a second" prints a list that can't be had as empty, a server publishes such a list as empty too, and the others as they are; it published none until all could be had.

### Rejected
- **Publishing at `tree`**: no problems, so a follower couldn't say why a server is red
- **The status's rows kept over the list's**: two sources for one row; the list is sent before the status it goes with, so it's never the staler
- **Protocol 7, its old fields kept for a while**: a follower on 7 would go on reading what's leaving, and no one would know when it could go

## Decision: a remote's tree is below its node, as its core judged it
A remote's node held its core's problems as its own, copied from what its core published, and nothing was below it, so its problems weren't on their nodes, and the graph drew its automations from the rows. A remote is a node like any other: a status, a list of problems and the nodes below it. Now the tree its core publishes is below its node: each of its nodes keeps the status its core gave it and passes up only those of its own problems that reached its core's head, so the remote's status is its core's, and its problems are on their nodes, named under the remote. The remote's own verdict is only what's its own: that it can't be reached, or runs another protocol. A remote that can't be reached has nothing below it: the last tree it sent says what was, not what is, and the status says what is; its rows, which say what it has, still list its automations as last seen.

Since, the remote's node stands for its core's head: while it's connected, its status is the head's, and so are its own problems. The head was the one node of its core's tree with none here, so what that core says of itself had nowhere to be: a remote whose daemon had stopped, its `serve` still answering, showed green. Its automations are only nodes here, with the status their core gave them: the rows it publishes are for lists, and the tree doesn't read them.

### Rejected
- **Judging its nodes again here, from their own problems**: whether one of its automations is off, or below one that stops it, isn't in what it publishes, so a node passing up what its core held back would turn the remote red where its core is fine
- **The last tree kept below a remote that can't be reached**: statuses nobody can vouch for, beside the one problem that's true
- **A remote's problems on the remote** (what it was): a second home for problems that have one on the server
- **The head as a node of its own below the remote**: a level under every remote that says the same as the remote does
- **A remote's automations told apart from its other nodes, on and busy worked out from its rows**: its core already judged both, and its head's status says whether any is on

## Decision: `status` is the tree, and nothing else
`status` had grown into the frontends' whole picture of the app: every automation's row (44 on my machine, most of the 54 KB it printed), a flat list of the reasons, the remotes, `busy`, `paused`, a summary, how many setup steps and notifications waited, what opening the app shows and the update just installed. Each was a second copy of something another command owns, and most weren't a status. What I expect of `status` is the tree with each node's status, not its verdict, so working a status out is all the core's and a reader only rebuilds the tree and reads it. Now `status [<node>]` answers one question, the status of a node and of everything below it, and its answer is that tree and the time it holds until: `schemaVersion`, `updatedAt`, `validUntil`, `nodes`, and with `graph` the drawing. Each node has its key, name, target, status (`health` and `idling`) and a one-line summary; the level says how much else: `minimum` is the head alone; `tree`, the default, every node below it once, each with the keys of the nodes directly below; `all` adds each node's two bags, its own problems and those that reach it from below, each naming its node; `graph` is `all` drawn. What left went where it belongs: the rows to `automations list --watch`; the flat list to the head's two bags; the remotes to `remotes list` and each remote's node; `busy` and `held` to `idling` (held is the core's own readers', in their snapshot); the update just installed to its notification; a notification waiting to the problem on what asked for it; setup's count and what opening the app shows to `setup --json`; the summary and `paused` to the head's summary. So a frontend follows two things, `status --watch --detail all` for its dot, its pulse and its menu's problems, and `automations list --watch` for its rows; each row carries its own status, so neither needs the other to draw itself. Printed, it's the tree, a line and a mark per node. `doctor`, which is `status --check`, prints at `all`, each node's own problems under it with their fixes, and fails with the head's summary, or with how many errors reach it when there are more than one. Every reader of `status` breaks (the frontends, the relay, the MCP `status` tool, anyone's scripts), so it's version 9, with schema 5.

Since, setup's count is a badge it words itself (`setup --json`'s `badge`, "2 to do"), as `update status` words its own: the frontends counted the head's problems marked `setup`, a rule of the core's worked out in each. They ask again when what reaches the head changes. Asking reads the sign-ins, the backend and the permissions again first ("setup reads what it lists before it answers"), which takes about 20 ms on Linux, so opening the app and the badge ask as anyone does.

### Rejected
- **The old fields kept beside the tree for a while**: every reader would go on reading what's leaving, and no one would know when it could go
- **`default` as the middle level's name**: `tree` says what it gives, whichever level is the default
- **The heartbeat on the head node**: it's when the answer stops holding, not part of any node's status, and a frontend's one judgement (no fresh status is red) reads it there
- **A count of the notifications waiting**: each is already a problem on the automation that asked, so a count beside it is a second rule for one fact; the notifications screen counts `notifications list --waiting`
- **The rows at a level of `status`**: a row is the list's, with its words and actions, and two sources for one row is what a server's rows had just stopped being
- **`doctor` at `tree`**: one short command should still say what's wrong and how to fix it
- **Setup as last judged, by a flag, for the badge and for opening the app**: a second answer to one question, to save a wait nobody sees

## Decision: an update counts as installing from the moment it starts
The daemon learnt that an update was installing only once `read the update` read its progress, up to 2 seconds later at the file watcher's pace, while the reading of the release that an update sends the daemon as it begins arrives at once. A wake in between decided from the state before the update, through either door. When the daemon had started it, the actuator `install updates`, which decided and started in one run, started a second, which on Linux asked `systemd-run` for the unit name the first had taken that second, failed, and was told as a failed update ("exit status 1"). When I had started it (`update`, or Install Now), the daemon started an automatic one beside mine, which wrote over my update's progress and refused at its lock.

Now an update's start is a fact from the moment it starts, on a node of its own (`update start`), and whatever starts an update writes it: the controller `decide when to update` as it decides, naming the release, and `update` as it begins an install (not a `--check`), once it holds the lock and before it reads the release. `install updates` hears the start and starts the release a start names, so a start written by `update` (mine, or the one it started) starts nothing. A start counts as an update installing until `read the update` reads one begun at or after it, so every wake before that sees it. It lapses after 5 minutes, longer than an update takes to write its progress and have it read, or at once when the clock is set back to before it, so a start whose progress never comes (the file deleted, its write failed) holds automatic updates back until the first reading of the release after that, within the hour, and not until the daemon restarts. It isn't saved: a daemon that starts again reads the progress itself.

### Rejected
- **A unit name no two starts share**: the second update still starts, writes over the first one's progress and refuses at the update lock; the name only hides the double start, and does nothing for one started by hand
- **The installer remembering what it started**: a hook holds no state of its own, and the controller's next decision and `update status`'s `waiting` couldn't see it
- **The installer hearing the update node, and starting while the start is newer than the progress read**: every reading of the release or the progress would wake it in the same gap, and only writing "started" would stop it starting twice, which an actuator can't do
- **Reading the progress at once, on the file's events rather than every 2 seconds**: it narrows the gap without closing it, since a wake that came before the read still decides from the state before it
- **The installer checking the update lock before it starts**: reading the outside isn't an actuator's, and an update takes the lock only once it runs, after the start
- **A start that stands until a progress reading ends it**: a progress file deleted, or never written, would stop automatic updates silently until the daemon restarts, which is worse than the false notice it prevents
- **One type for the update's start and a permission's request**: they share a shape and nothing else; a permission's request is followed until the permission changes, for 3 minutes at most, and a start ends when a progress reading begun since is read, and each is read by its own code

## Decision: a row's colour and words are its node's
An automation's row worked out its own health and summary, by a rule beside its node's: while its run was going or queued only an error counted, so a row said "Running since 09:20" in green where its node, in the same status, was yellow for its gaps. Now a row's `health` is its node's status and its `summary` the one the edge words from its node, so the menu, the window, the CLI, the tree and the graph say the same of one automation. A running automation with runs to catch up shows yellow and says so; its dot still pulses, which is what says it's running.

Since, a stream's row reads its node too, where it worked its health out by a second rule from its problems. One thing is the row's own: while a run holds an app it needs closed, it's grey and says so ("Stopped: …"), which its node, with nothing wrong, doesn't. And a list ranked by what matters moves rows, not sections: a frontend that shows a section per remote keeps them in the order of the remotes below the head.

### Rejected
- **A run hiding what only needs attention** (what it was): gaps are there whether or not it's running, and a row turning green for the length of a run says they went
- **The node following the row's rule**: the app's colour would change with every run of an automation with gaps
