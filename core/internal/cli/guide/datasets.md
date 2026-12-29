# Adding a dataset

A dataset is files that several automations share: one writes them, another reads them, and none has to know the others. Its author says once, in its `dataset.yaml`, which kinds of file it keeps and what fits in each, and the dataset refuses anything else, whoever asks. Nothing reaches its files but four commands: list, read, write and delete one file.

## Example
`field-notes/dataset.yaml`:
```yaml
description: What I noticed each day, and a report of each week
version: 1
files:
  note:
    path: notes/*/*.json          # notes/2026-01-31/0900.json
    keep: forever
    schema:
      type: object
      required: [at, text]
      additionalProperties: false
      properties:
        at: {type: string, pattern: '^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}'}
        text: {type: string, minLength: 1}
  report:
    path: reports/*.json
    keep: forever
    schema:
      type: object
      required: [week, summary]
      properties:
        week: {type: string}
        summary: {type: string}
```

## Keys
%{table:datasetFields}

- Every file is JSON, of at most %{datasetFileLimit} KB. A file's name can't have any of `<>:"|?*\` in it, nor begin with a dot
- A schema is checked as it's written: a keyword that isn't JSON Schema's is refused, and so is one that nothing would check, such as `format` (use `pattern`). It can refer to its own `$defs`, never to another file or a URL
- What a file's path says (its day, say) isn't in the schema. If it matters to who reads it, keep it in the file too

## After writing it
1. `%{command} datasets add <name> --from <folder>/dataset.yaml`: copies it into the app; it starts untrusted. An agent adds or trusts one only when the person asks
2. `%{command} datasets trust <name>`: the person reviews what it keeps, and trusts it. Trusting an automation that uses it, itself or through a plugin, trusts it too
3. After changing it: `%{command} datasets update <name> --from <folder>/dataset.yaml`, then trust it again

`%{command} datasets show <name>` says where its files are. They're apart from its `dataset.yaml`: updating the dataset, or removing it (`%{command} datasets remove <name>`), leaves them there. One that something uses can't be removed.

## Using it
- `%{command} datasets files list <dataset> ['<pattern>']`: its files, or those whose path is like the pattern (`'notes/2026-01-31/*.json'`), with `--json` for a program
- `%{command} datasets files read <dataset> <file>`: prints one, as it was written
- `%{command} datasets files write <dataset> <file>`: writes what it's given on stdin, or in `--from <path>`, over what's there. One that doesn't fit is refused, and the error says why
- `%{command} datasets files delete <dataset> <file>`

A **program** names the datasets it uses in its `automation.yaml` and runs the commands, which it finds by its environment:
```yaml
executable: ./take-note
writes: true
datasets: [field-notes]
```
```sh
#!/bin/sh
printf '{"at": "%s", "text": "Up"}' "$(date +%Y-%m-%dT%H:%M)" |
  "$%{appEnv}" --config "$%{configEnv}" datasets files write field-notes "notes/$(date +%Y-%m-%d/%H%M).json"
```

A **prompt** has no tools for a dataset: it uses one through a plugin you write (`%{command} guide plugins`), whose tools say what they're for in your own words and offer no more than you want. The plugin names the dataset in its `plugin.yaml` (`datasets: [field-notes]`), and its server runs the same commands the same way: `%{appEnv}` and `%{configEnv}` are in its environment too. Give the error of a write that's refused back to the model, which can then correct what it wrote.

A stream can't use one: it only says what happened, and what acts on that writes it down.

While a dataset something names is missing, doesn't load, isn't trusted, can't be written to or has files of another version, it's red, and what uses it doesn't run.

## Another version
A change that lets less in, or renames something, leaves files that don't fit any more: reading one is refused. Give the dataset the next `version` when that happens. The files of each version have a folder of their own (`v1`, `v2`) and nothing moves them from one to the next by itself: until you've converted the old ones and moved them, or put the old version back, the dataset is red.
