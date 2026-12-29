# Templates

Automations, streams, apps, plugins and datasets tracked here so anyone can install them as is or adapt them, project-specific ones included. The app ships none of its own. An app built on the engine ships its own folder; with none, `autono templates list` is empty and setup's templates step has nothing to offer.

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
  - `autonomator.parameters`: values asked for at install, stored as the automation's settings (`automations.<name>.params.<param>`), used in the prompt as `{{param}}`
  - `autonomator.platforms`: the OSes it runs on (e.g. `[macos]`); others don't offer it
- **A folder** holding `template.yaml` and the files of what it installs, whose file says what it is: `routine.yaml` or `program.yaml` (a routine: a program beside its executable), `hook.yaml` (a hook: a program beside its executable) or `hook.prompt` (a hook: a prompt), `stream.yaml` (a stream), `app.yaml` (an app), `plugin.yaml` (a plugin) or `dataset.yaml` (a dataset). Everything else in the folder is installed with it. `template.yaml` has `description`, `version`, `changes`, `platforms`, `params` (filled into its files at install) and `build` (the command that builds its executable from source).

## What a template brings

One install sets up all that a template needs, so there's no list to write: it's read from the files themselves. An automation brings its stream, the plugins in its `servers`, and the apps, datasets and automations (`relies-on`) it names; a plugin brings its datasets, and the plugin it's an account of; and each of those brings what it needs in turn. Each is found by its kind and name among the templates (a plugin `cogsworth` is the folder `cogsworth/` with a `plugin.yaml`), so a kind can't have two templates of one name that others need, and none can need each other.

- `templates list` shows them in its `with`. A stream or a dataset isn't listed by itself: it's nothing to install alone
- A stream, dataset or automation that no template is, or that can't run here, is an error. A plugin or an app may be one that the person already has, or adds
- What's installed under that name already is kept as it is, and said. If the name is taken by something of another kind, nothing is installed
- If one can't be installed, those installed before it are taken out again. A dataset's files are never touched
- Everything starts off and untrusted, and no plugin is started. Trusting an automation trusts all that's below it, and turns on only it: the others are turned on with `autono automations resume <name>`
- The `params` of all of them are asked for together, each name once, so one `project` can fill the program and the prompt alike. In a folder's `hook.prompt`, a param can fill a fixed value (`autonomator.fixed: {cogsworth: {project: "{{project}}"}}`), which the model can't change (`autono guide automations`)
- `templates outdated` offers an update with all that's changed below it, plugins and datasets included, and what a new version needs that isn't installed. A dataset's new version converts its files by itself once it's trusted

A template's project is its folder under `projects/` (e.g. `acme`): setup asks which projects you work on, then offers those projects' templates and the ones with no project. `autono templates list` shows them; `autono templates install <tags>/<name>` installs one (never over an existing name), off and untrusted. The tags only organise templates: what's installed doesn't keep them.

A template that doesn't load is skipped by `templates list` and `templates outdated` with a warning saying why, and the others still install. Every template here must load cleanly (a folder's files as install reads them, all that it brings found once), and a prompt file must also declare its outcome contract, include `{{> memories}}` and render with the standard inputs: `autonomator.CheckTemplates(<folder>)`, which an app built on the engine calls from a test, checks them all.
