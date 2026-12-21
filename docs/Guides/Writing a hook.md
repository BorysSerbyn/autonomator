Back to [[Home]]. See also [[Guides/Writing a program|Writing a program]], [[Spec/Requirements/Functional/Functional Requirements#Hooks|Hooks]].

A hook is a prompt or a program run when something happens, instead of on a schedule: open Google Meet when a meeting starts, look at new email as it comes. What happens comes from a stream, a program the app runs that prints events; the hook says whose events it acts on and what it does. An LLM hook is a prompt, kept as `automations/prompts/<name>.prompt`; a program hook is a `automation.yaml` beside its executable, kept in `automations/programs/<name>/`. The reference is in the app, so it matches the version installed:

```sh
autono guide hooks
```

It has an example stream, a program hook and an LLM hook, every key, the event format, what each kind of hook gets, and the steps once they're written. What follows is what the guide leaves out.

## Writing a stream
Run it by hand first: a poll stream is a program that reads `$PA_CURSOR`, prints JSON lines and exits, so `PA_CURSOR= ./calendar-watch` shows what the app would get. Give each event an ID that stays the same when it's printed again (the calendar event's ID with its start time, say): that's how the app acts on it once. List every type it prints under `events`, each with a label that reads after "When" (`meeting.started: A meeting starts`): hooks pick from them, the app says "When A meeting starts (from calendar)", and a type it prints that isn't listed is dropped. Build it for the machine it runs on, as a program, and call anything it needs by its full path.

## Permissions and apps
A stream that reads the keyboard needs Input Monitoring, one that reads Calendar needs Calendars: say so in its `stream.yaml` (`permissions: [input-monitoring]`), and in a program hook's `automation.yaml` for what its program needs. An LLM hook declares none: it needs what its plugins declare, and Notifications when it lists `notify_me`. A stream can name apps it needs running (`needs`), but never holds one; a program hook can do both (`needs`, `holds`). The hook's review lists them all with their state, and until each is granted the hook shows why it can't run and its stream isn't started, rather than failing when the first event comes. `autono permissions request input-monitoring` asks macOS as the app; if it asked before, turn it on in System Settings at the address the command prints. `autono permissions list` shows what the daemon found.

## Trying a hook
There's no run now for a hook, since it runs for an event: `automations fire` gives it a sample, a line as its stream would print it, in a file (`--event`) or as text (`--event-json`). With `--dry-run`, an LLM hook's writes are intercepted and a program hook that writes is passed `--dry-run`; `--extra` gives that run extra instructions (a program hook: arguments), as `run` does. In the menu bar app, a hook's screen (**Hooks ›**) does the same with **Fire…**: see [[Guides/The menu bar app#A hook's screen|A hook's screen]].

## Opening apps
On macOS a hook's program can open an app as from a terminal (`open -a`, `open <url>`). On Linux it gets the desktop session's display variables when the daemon has them; under systemd that's when the session hands them to systemd's user manager, as GNOME and KDE do. If an app doesn't open, add `systemctl --user import-environment DISPLAY WAYLAND_DISPLAY XAUTHORITY` to the session's startup, then restart the daemon (`autono login-items stop`, then `start`).

## Changing them
Add a hook from its file in a terminal: `autono automations create <name> --from <file>` (a `.prompt` file, or a `automation.yaml` with its executable beside it), or `autono automations create <name>` for a prompt's text. The files are copied into the app's own folders, and the copies are what run. After a change, `autono automations update <name> --from <file>` or `autono streams update <name> --from <folder>/stream.yaml`, then trust it again: another action, stream or event type for a hook, or another executable for a stream, needs a new review. Trusting a hook (`autono automations trust <name>`, or **Turn On…** on its screen) trusts its stream too when it needs it, in the same review, which shows the stream and each app it needs that isn't trusted, with what each runs and its checksums; `autono streams trust <stream>` shows and trusts a stream's untrusted apps the same way. A stream that can't open an app it needs says so on its screen and in `streams show`, rather than looking ready. Claude can add hooks, fire, pause and stop them, and trusts one, or adds a stream, only when you ask it to.
