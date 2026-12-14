# Templates

Routines, hooks, streams and apps tracked here so anyone can install them as is or adapt them, project-specific ones included. The app ships one: `app-events/`, a stream of the app's own notifications and health changes (it runs `autono events` through `$PA_APP`, with `$PA_CONFIG`), on macOS and Linux. An app built on the engine ships its own folder; with none, `autono templates list` is empty and setup's templates step has nothing to offer.

Templates are grouped by tags, as folders, general to specific:

```
templates/
  standup.prompt           a prompt routine for anyone
  personal/
    digest.prompt
    backup/                a folder template
      template.yaml
      routine.yaml
      main.go
  projects/
    acme/                  for members of the acme project only
      standup.prompt
```

A template is either:
- **A prompt file** (`<name>.prompt`, `_<name>.prompt` partials), a routine's prompt as it is. Like any prompt routine, it declares its outcome contract (`autono guide routines`, "How a run ends"): `autonomator.outcome.done` and `autonomator.outcome.nothingToDo` (`[]` for none; keep it to one case at most), or it won't install. It may have two extras:
  - `autonomator.parameters`: values asked for at install, stored as per-routine settings (`routines.<name>.params.<param>`), used in the prompt as `{{param}}`
  - `autonomator.platforms`: the OSes it runs on (e.g. `[macos]`); others don't offer it
- **A folder** holding `template.yaml` and the files of what it installs, whose file says what it is: `routine.yaml` or `program.yaml` (a routine: a program beside its executable), `hook.yaml` (a hook: a program beside its executable) or `hook.prompt` (a hook: a prompt), `stream.yaml` (a stream) or `app.yaml` (an app). `template.yaml` has `description`, `version`, `changes`, `platforms`, `params` (filled into its files at install) and `build` (the command that builds its executable from source). A hook brings its stream's template, and what needs an app brings the app's: `templates list` shows them in its `with`.

A template's project is its folder under `projects/` (e.g. `acme`): setup asks which projects you work on, then offers those projects' templates and the ones with no project. `autono templates list` shows them; `autono templates install <tags>/<name>` installs one (a prompt into `routines/prompts/`, a program into `routines/programs/<name>/`, a hook into `hooks/prompts/` or `hooks/programs/<name>/`; never over an existing name), off and untrusted. The tags only organise templates: what's installed doesn't keep them.

A template that doesn't load is skipped by `templates list` and `templates outdated` with a warning saying why, and the others still install. Every template here must load cleanly (a folder's files as install reads them, the stream or app it brings found once), and a prompt file must also declare its outcome contract, include `{{> memories}}` and render with the standard inputs: `autonomator.CheckTemplates(<folder>)`, which an app built on the engine calls from a test, checks them all.
