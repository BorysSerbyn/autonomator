# Adding an app

An app is software outside %{command} that its routines, hooks and streams depend on: an app on the desktop, a daemon, a service. It's described once, by an `app.yaml` beside two scripts: one that opens it and one that quits it. Its process name says whether it's running. An app's scripts run only once it's trusted.

## Example
`photos/app.yaml`:
```yaml
description: Apple Photos
process: Photos        # its process, as the OS lists it
start: ./start         # relative to this file
stop: ./stop
```
`photos/start` and `photos/stop`, on macOS:
```sh
#!/bin/sh
open -g -a Photos
```
```sh
#!/bin/sh
osascript -e 'quit app "Photos"'
```
On Linux, a start script detaches what it opens so it outlives the script (`setsid -f photos-app`); on Windows, the scripts are PowerShell (`Start-Process`, `Stop-Process`). A start script that can't open it says why on stderr and exits non-zero: e.g. that it isn't installed.

## Keys
%{table:appFields}

## After writing it
1. `%{command} apps add <name> --from <folder>/app.yaml`: copies it and its two scripts into the app; it starts untrusted. Only the person adds an app, never Claude
2. `%{command} apps trust <name>`: the person reviews its process and the scripts' checksums, and trusts it
3. After changing it: `%{command} apps update <name> --from <folder>/app.yaml`, then trust it again. Another script, another process or a changed `app.yaml` takes the trust away

`%{command} apps list` and `%{command} apps show <name>` say whether each is running and trusted. An app's name is shared with routines, hooks and streams: no two of them have the same name.

## Sharing it as a template
A folder in the app's templates, `templates/<tags>/<name>/`: `app.yaml`, its two scripts, and `template.yaml` with `description`, `platforms` (`macos`, `linux`, `windows`; scripts are usually for one OS) and `params` (each `{{name}}` in `app.yaml` is filled in at install). Its scripts are copied, never built. `%{command} templates install <tags>/<name>` adds it as `apps add` would
