# Adding an app

An app is software outside %{command} that its routines, hooks and streams depend on: an app on the desktop, a daemon, a service. It's described once, by an `app.yaml` beside three scripts: one that says whether it's running, one that opens it and one that quits it. An app's scripts run only once it's trusted; until then whether it's running is unknown.

## Example
`photos/app.yaml`:
```yaml
description: Apple Photos
running: ./running     # relative to this file
start: ./start
stop: ./stop
```
`photos/running`, `photos/start` and `photos/stop`, on macOS:
```sh
#!/bin/sh
pgrep -xq Photos
```
```sh
#!/bin/sh
open -g -a Photos
```
```sh
#!/bin/sh
osascript -e 'quit app "Photos"'
```
The running script exits 0 when it's running and 1 when it isn't, as `pgrep` does; any other exit code, or no answer within 10 seconds, is an error, never "not running": opening and holding the app fail rather than act on it, and `apps list` says unknown. It's asked often, by runs, the scheduler and status, so it answers quickly. A desktop app's process name is usually enough; for a service or a container, ask what knows it rather than a process name others may share: its manager (`systemctl --user is-active --quiet photos || exit 1`: a tool's own codes for "not running" become 1), a container's state (`[ "$(docker inspect -f '{{.State.Running}}' photos)" = true ]`), or a health check (`curl -fsS http://localhost:8080/health >/dev/null || exit 1`). On Linux, a start script detaches what it opens so it outlives the script (`setsid -f photos-app`); on Windows, the scripts are PowerShell (`Get-Process`, `Start-Process`, `Stop-Process`). A start script that can't open it says why on stderr and exits non-zero: e.g. that it isn't installed.

## Keys
%{table:appFields}

## After writing it
1. `%{command} apps add <name> --from <folder>/app.yaml`: copies it and its three scripts into the app; it starts untrusted. Only the person adds an app, never Claude
2. `%{command} apps trust <name>`: the person reviews its scripts' checksums, and trusts it
3. After changing it: `%{command} apps update <name> --from <folder>/app.yaml`, then trust it again. Another script or a changed `app.yaml` takes the trust away

`%{command} apps list` and `%{command} apps show <name>` say whether each is running and trusted. An app's name is shared with routines, hooks and streams: no two of them have the same name.

## Naming the apps something needs
A program, a program hook or a stream lists them in its file:
```yaml
executable: ./export
writes: true
needs: [photos]
```
A plugin compiled into the app lists them in Go among its dependencies, each optionally with the tools that need it (connecting to the plugin then doesn't open it; only routines and hooks that allow one of those tools need it):
```go
p.Dependencies = []pluginapi.Dependency{
	pluginapi.App("imcp"),
	pluginapi.App("mail").ForTools("mail_messages_search"),
}
```
A run opens the apps it needs first, with their start scripts, and waits up to 20 seconds for each to say it's running; while something that's on needs an app, the scheduler keeps it open (`apps.keep-open`). `%{command} apps open <name>` opens one now. A hook whose stream needs an app that isn't running hears nothing until it is. An app something needs can't be deleted; `%{command} apps show <name>` says what needs it. Nothing stops the person quitting an app by hand: the scheduler opens it again within five minutes.

## Holding an app closed
Some work needs an app quit while it runs: backing up its library, say. A program or a program hook lists those apps in its file, and a plugin in Go among its dependencies (`pluginapi.App("photos").Off()`, with the same optional `ForTools`):
```yaml
executable: ./backup
writes: true
holds: [photos]
```
Before the run, the first hold quits the app with its stop script and waits for its running script to say it isn't; if it isn't, the run fails and nothing is killed. Holds of one app may overlap: after the last one, the app is opened again, if it was running before the first. If it can't be (its start script fails, or it's no longer trusted), it stays a problem of the app (`%{command} apps show <name>`, `%{command} doctor`, setup, and one notification) and the scheduler tries again every 5 minutes until it runs. Meanwhile runs that need it wait (their status says so), nothing opens it (`apps open` refuses, the scheduler waits), and streams that need it stop without an error. A stopped run's holds end once its program has exited: give it a `stop-grace` long enough to stop its work cleanly. A hold whose run died is released, and the app reopened, by the scheduler. A dry run holds nothing. An app something holds can't be deleted. `%{command} apps show <name>` says what holds it. Streams can't hold an app, and nothing can both need and hold one.

## Sharing it as a template
A folder in the app's templates, `templates/<tags>/<name>/`: `app.yaml`, its three scripts, and `template.yaml` with `description`, `platforms` (`macos`, `linux`, `windows`; scripts are usually for one OS) and `params` (each `{{name}}` in `app.yaml` is filled in at install). Its scripts are copied, never built. `%{command} templates install <tags>/<name>` adds it as `apps add` would. A program, hook or stream template that `needs` an app brings its template along, installed with it while the app isn't installed
