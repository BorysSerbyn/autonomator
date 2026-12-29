# Writing a program

An automation's action is an LLM prompt (`%{command} guide automations`) or a program, an executable: for work that needs no judgement, done the same way every time. Any executable will do; a Go binary is the usual one. Beside it goes its file, `automation.yaml`: the program's keys and its schedule. A program run on a stream's events (`on` instead of `schedule`) is a hook (`%{command} guide hooks`).

## Example
```yaml
description: Backs up my notes to the NAS
executable: ./backup       # relative to this file
writes: true               # required: can it change anything?
args: [--quiet]
schedule: "0 2 * * *"      # optional, cron, local time
timeout: 10m
secrets:
  - name: nas-token        # passed as $NAS_TOKEN (or name an env)
```

## Keys
%{table:programFields}

What sets it off, and how its runs go (each also a setting, `automations.<name>.<key>`):
%{table:triggerFields}

## What it gets
- **Success** is exit code 0. One line saying what it did, or why it failed, goes in the file named by `$%{resultEnv}`: run history shows it. Without one, a failure's reason is its output's last line
- **Dry runs**: with `writes: true` it's passed `%{dryRunFlag}` and must change nothing; with `writes: false` a dry run runs it as it is
- **Environment**: a fixed PATH (`%{programPath}`), `HOME`, `TMPDIR`, its secrets, `$%{triggerEnv}` (`schedule`, `manual`, `backfill`, `catch-up`, or `event` on events), `$%{forEnv}` (the time it runs for) and `$%{runIDEnv}`, and `$%{appEnv}` and `$%{configEnv}`, for running the app's own commands (`"$%{appEnv}" --config "$%{configEnv}" …`). Call anything else by its full path. It works in a folder of its own, kept between runs. On events, it gets its event as one JSON object on stdin (`%{command} guide hooks`)
- **Notifications**: each JSON object it writes to the file named by `$%{notifyEnv}`, one a line, is one of the app's notifications about the run: `title` (required), `body`, `url` (an http or https link a click on it opens), `urgent` (breaks through focus modes) and `acknowledge` (it waits for me to acknowledge it, and the app stays red until I do; needs a `body`). E.g. `printf '%s\n' '{"title":"Review requested","url":"https://github.com/o/r/pull/7"}' >> "$%{notifyEnv}"`. At most %{notifyLimit} a run; a bad line is in the run's record and doesn't fail it; a dry run notifies nothing, saying what it would have
- **Output**: stdout and stderr go to the run's log and history, the first and last %{outputHalf} KiB when there's more
- **Permissions**: what the OS must allow it (`permissions`: one of those `%{command} guide plugins` lists, e.g. `screen-recording`). While one isn't granted it doesn't run, saying which and where it's turned on (`%{command} permissions request <permission>` asks for it)
- **Datasets**: files it shares with other automations, through the datasets it names (`%{command} guide datasets`)
- Stopping it, or its timeout, ends it and everything it started (SIGTERM, then SIGKILL after its `stop-grace`: 5s unless given)

## After writing it
1. `%{command} automations create <name> --from <folder>/automation.yaml`: copies it and its executable into `automations/programs/<name>/`; starts paused and untrusted
2. `%{command} auth login <name>` for its secrets, if it has any
3. `%{command} automations trust <name> --resume`: the person reviews, trusts and turns it on
4. `%{command} run <name> --dry-run`, once trusted
5. After rebuilding: `%{command} automations update <name> --from <folder>/automation.yaml`, then trust it again

## A health check
Whether a service is up is a routine: the repository's `examples/health-check` asks the endpoints in its `args` every five minutes, all at once, and fails when one still doesn't answer with a 2xx status after two retries. Copy the folder, set the URLs in its `automation.yaml` and add it: its turning red, and well again, are the app's notifications, once each. It runs on the machine it checks from, so it can't report that machine, or the daemon, being down. For a job that should have run, use a dead man's switch (`%{command} guide hooks`, Expecting events).

## Sharing it as a template
A folder in the app's templates, `templates/<tags>/<name>/`: `automation.yaml` (or a former `routine.yaml`, `hook.yaml` or `program.yaml`), its executable (a script) or its source, and `template.yaml` with `description`, `platforms` (`macos`, `linux`, `windows`), `params` (`name`, `type`, `default`, `description`; each `{{name}}` in `automation.yaml` is filled in at install) and, for source, `build: {command: [go, build, -o, "{{output}}", .], dir: <its source, relative>}`, run at install with the person's toolchain. `%{command} templates install <tags>/<name>` adds it as `automations create` would
