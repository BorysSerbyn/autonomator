Back to [[Home]]. See also [[Guides/Routines|Routines]], [[Spec/Requirements/Functional/Functional Requirements#Programs|Programs]].

A program is the kind of routine that runs an executable, where the other kind runs a prompt: for work that needs no judgement, done the same way every time. It's scheduled, run, stopped, paused and trusted like any routine, and shows up beside them. The reference is in the app, so it matches the version installed:

```sh
autono guide programs
```

It has an example `automation.yaml`, every key, what a program gets (its exit code, `$PA_RESULT`, notifying you through `$PA_NOTIFY`, dry runs, its environment, its output) and the steps once it's written. What follows is what the guide leaves out.

## Building it
Build it for the machine it runs on: a Go program for an Apple silicon Mac is `GOOS=darwin GOARCH=arm64 go build`. Anything it calls must be named by its full path or be on the guide's fixed PATH: it doesn't get your shell's.

## Permissions
If it needs something macOS guards (the screen, Calendars, Accessibility), list it in `automation.yaml`'s `permissions`. Until each is granted it doesn't run and says which, with where it's turned on: `autono permissions request <permission>` asks macOS as the app. An app it needs running goes in `needs`, one it must have closed while it runs (backing up its library, say) in `holds`: each is an app you've added (`autono guide apps`), opened before the run, or quit for it and reopened after. Trusting it covers them: adding one later needs a new review.

## Changing it
The executable and `automation.yaml` are copied into the app's own folder, `automations/programs/<name>/`, and that copy is what runs; it works in its data folder, kept between runs. After rebuilding, `autono automations update <name> --from <folder>/routine.yaml`, then trust it again: a new executable, or a changed `automation.yaml`, needs a new review. Until it's trusted it can't be run, not even as a dry run, so the app doesn't offer to. Claude can add, run and stop programs too, and trusts one only when you ask it to.
