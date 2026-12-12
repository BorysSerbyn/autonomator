Back to [[Home]]. See also [[Guides/Routines|Routines]], [[Guides/Writing a stream|Writing a stream]].

A routine's action can be a program, an executable, rather than a prompt: for work that needs no judgement, done the same way every time. Its file is `routines/<name>/routine.yaml`, beside the executable; it runs on a schedule, by hand or on a stream's events ([[Guides/Writing a stream|Writing a stream]]), and is run, stopped, paused and trusted like any routine. The reference is in the app, so it matches the version installed:

```sh
autono guide programs
```

It has an example `routine.yaml`, every key, what a program gets (its exit code, `$PA_RESULT`, notifying you through `$PA_NOTIFY`, dry runs, its environment, its output) and the steps once it's written. What follows is what the guide leaves out.

## Building it
Build it for the machine it runs on: a Go program for an Apple silicon Mac is `GOOS=darwin GOARCH=arm64 go build`. Anything it calls must be named by its full path or be on the guide's fixed PATH: it doesn't get your shell's.

## Permissions and apps
If it needs something macOS guards (the screen, Calendars, Accessibility), list it in `routine.yaml`'s `permissions`. Until each is granted it doesn't run and says which, with where it's turned on: `autono permissions request <permission>` asks macOS as the app. An app it needs running goes in `needs`, one it must have closed while it runs (backing up its library, say) in `holds`: each is an app you've added (`autono guide apps`), opened before the run, or quit for it and reopened after. Changing any of these changes the file, so it needs a new review.

## Changing it
`routines add <name> --from <folder>/routine.yaml` copies the executable and `routine.yaml` into `routines/<name>/`, and that copy is what runs; it works in `routine-data/<name>/`, kept between runs. After rebuilding, `autono routines update <name> --from <folder>/routine.yaml`, then trust it again: a new executable, or a changed `routine.yaml`, needs a new review. Claude can list, run and stop programs, but only you add or trust one.
