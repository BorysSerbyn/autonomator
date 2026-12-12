Back to [[Home]]. See also [[Guides/Writing a routine|Writing a routine]], [[Guides/Writing a program|Writing a program]], [[Guides/Routines|Routines]].

A routine can run when something happens instead of on a schedule: open Google Meet when a meeting starts, look at new email as it comes. What happens comes from a stream, a program the app runs that prints events; a routine says whose events it acts on with `on` in its file (`autonomator.on` in a prompt), and its action, a prompt or a program, is written as any routine's. The reference is in the app, so it matches the version installed:

```sh
autono guide streams
```

It has an example stream, a program and a prompt on its events, every key, the event format, what each action gets, and the steps once they're written. What follows is what the guide leaves out.

## Writing a stream
Run it by hand first: a poll stream is a program that reads `$PA_CURSOR`, prints JSON lines and exits, so `PA_CURSOR= ./calendar-watch` shows what the app would get. Give each event an ID that stays the same when it's printed again (the calendar event's ID with its start time, say): that's how the app acts on it once. List every type it prints under `events`, each with a label that reads after "When" (`meeting.started: A meeting starts`): routines pick from them, the app says "When A meeting starts (from calendar)", and a type it prints that isn't listed is dropped. Build it for the machine it runs on, as a program, and call anything it needs by its full path.

## Permissions and apps
A stream that reads the keyboard needs Input Monitoring, one that reads Calendar needs Calendars: say so in its `stream.yaml` (`permissions: [input-monitoring]`), and in a program's `routine.yaml` for what its program needs. A prompt declares none: it needs what its plugins declare (notify's `notifications`). A stream can name apps it needs running (`needs`), but never holds one. The routine's review lists them all with their state, and until each is granted the routine shows why it can't run and its stream isn't started, rather than failing when the first event comes. `autono permissions request input-monitoring` asks macOS as the app; if it asked before, turn it on in System Settings at the address the command prints. `autono permissions list` shows what the scheduler found.

## Trying it
A routine on events runs for an event, so running it by hand takes a sample, a line as its stream would print it: `autono run <name> --event sample.json` (or `--event-json '<json>'`), with `--dry-run` to intercept a prompt's writes or pass a program that writes `--dry-run`. In the menu bar app, its screen does the same with **Run with an Event…**: see [[Guides/The menu bar app#A routine's screen|A routine's screen]].

## Opening apps
On macOS a routine's program can open an app as from a terminal (`open -a`, `open <url>`). On Linux it gets the desktop session's display variables when the scheduler has them; under systemd that's when the session hands them to systemd's user manager, as GNOME and KDE do. If an app doesn't open, add `systemctl --user import-environment DISPLAY WAYLAND_DISPLAY XAUTHORITY` to the session's startup, then restart the scheduler (`autono login-items stop`, then `start`).

## Changing them
The files are copied into the app's own folders, and the copies are what run. After a change, `autono routines update <name> --from <file>` or `autono streams update <name> --from <folder>/stream.yaml`, then trust it again: another action, stream or event type for a routine, or another executable for a stream, needs a new review. Trusting a routine (`autono routines trust <name>`, or **Trust and Turn On…** on its screen) trusts its stream too when it needs it, in the same review. Claude can list, run, pause and stop routines on events and streams, but only you add or trust one.
