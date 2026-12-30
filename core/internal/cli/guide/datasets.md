# Adding a dataset

A dataset is files that several automations share: one writes them, another reads them, and none has to know the others. Its author says once, in its `dataset.yaml`, which kinds of file it keeps, what fits in each and how long it's kept, and the dataset refuses anything else, whoever asks. Nothing reaches its files but four commands: list, read, write and delete one file. The rest it does by itself, once it's trusted: no command cleans it up or converts it.

## Example
`field-notes/dataset.yaml`:
```yaml
description: What I noticed each day, and a report of each week
version: 1
files:
  note:
    path: notes/*/*.json          # notes/2026-01-31/0900.json
    keep: 90d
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
- How long a file is kept counts from when it was last written, by its modified time, and it's deleted within minutes of that being over. A file copied in by hand counts from the time it was given
- What a file's path says (its day, say) isn't in the schema. If it matters to who reads it, keep it in the file too

## After writing it
1. `%{command} datasets add <name> --from <folder>/dataset.yaml`: copies it into the app, and its migrate script if it has one; it starts untrusted. An agent adds or trusts one only when the person asks
2. `%{command} datasets trust <name>`: the person reviews what it keeps and the script it runs, and trusts it. Trusting an automation that uses it, itself or through a plugin, trusts it too
3. After changing it: `%{command} datasets update <name> --from <folder>/dataset.yaml`, then trust it again. Until then it does nothing, its own work included

`%{command} datasets show <name>` says where its files are. They're apart from its `dataset.yaml`: updating the dataset, or removing it (`%{command} datasets remove <name>`), leaves them there. Once it's removed, nothing deletes them when their time is over. One that something uses can't be removed.

A template can bring one too (`dataset.yaml` in its folder, with its migrate script), and one that brings an automation or a plugin brings the datasets it uses, untrusted. A new version of the template is a new version of the dataset, converted as below. Undoing an install that failed leaves its files, as removing it does.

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

While a dataset something names is missing, doesn't load, isn't trusted, can't be written to, or holds files its `dataset.yaml` doesn't fit, it's red, and what uses it doesn't run. Its files can't be listed, read, written or deleted meanwhile, except that one that only can't be written to can still be listed and read.

## Another version
A change that lets less in, or renames something, leaves files that don't fit any more. Give the dataset the next `version` then, and a script that converts what's there:
```yaml
version: 2
migrate: ./migrate     # relative to this file
```
```sh
#!/bin/sh
set -e
find notes -name '*.json' | while read -r file; do
  jq '.text |= ltrimstr("- ") | .mood = "unknown"' "$file" > "$file.new" && mv "$file.new" "$file"
done
```
- It runs once, as soon as the new version is trusted, in a folder that holds a copy of the files, and changes them there until they fit. It's given the version they're of as its argument, which may be older than the last one: exit non-zero for one it can't convert
- When it ends, every file in the folder has to fit the new `dataset.yaml`, so it leaves nothing else there. It has %{convertsWithin}
- A file keeps its age if it stays at its path. One it makes at another path needs the time of the file it's made from (`mv` keeps it; otherwise `touch -r <old> <new>`), or its time would start over: if it's of a kind that isn't kept forever, the conversion fails and says which
- Meanwhile the dataset can't be used, and what uses it waits
- What's written straight to the earlier version's folder from then on isn't converted: it's set aside (below)
- If it fails, the files are as they were and the dataset is red, saying why. It isn't tried again until its `dataset.yaml` or script changes, or the daemon restarts. Put the earlier version back to go on as before
- The files as they were stay for %{earlierKept}, each until its own time is over. To go back to them: `datasets update` with the earlier `dataset.yaml`, move the new version's folder (`v2`) out of the dataset's, then trust it

Rules that change with no new version are taken if everything there fits them. If something doesn't, the dataset is red and moves nothing: put the rules back, or make it a new version. How long files are kept, or a description, can change at any time.

## What's in its folder
Each version has a folder (`v2/`) with its files in `files/`, beside the `dataset.yaml` they fit. The highest version is what the dataset holds; the ones below it are as they were when they were converted (`converted.json` says what was).

Something can still write there without the commands. Every few minutes the dataset looks through what's new, and moves what isn't its own to `set-aside/`: a file that doesn't fit, or one that's anywhere but in the `files/` of what it holds. It's red until `set-aside/` is empty, saying what's there and why, but it goes on working, as what's left fits. A file there is still deleted when the time of its kind is over. One whose kind can't be told, as no kind has its path or the rules of its version aren't known any more, stays until you empty the folder. An automation that relies on one that uses it waits (`relies-on`). Names that begin with a dot are left alone.
