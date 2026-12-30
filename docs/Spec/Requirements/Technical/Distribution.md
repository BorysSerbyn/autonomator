Back to [[Home]]. See also [[Spec/Requirements/Functional/Distribution|Functional: Distribution]], [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]], [[Spec/Technical Decisions|Technical Decisions]].

## Repository
- **Public, and so are its releases**, under the PolyForm Shield License 1.0.0. Every release artifact carries `LICENSE.md`
- **`make ci`** runs every check on my machine, macOS or Linux, before a push; GitHub runs them for Linux on every push, for macOS only when I start them, and only builds for Windows until a release, which is install-tested there. Each step is timed
- **`make perf` and `make perf-reads`** compare the daemon's cost, and how long its reads take, between two builds. They're run by hand, in a container
- **What differs by the OS building** is in `scripts/host/` alone

## Versions
- **Git tags `vX.Y.Z` are the only source**, built into every binary, so they all report the same one. `make release PART=major|minor|patch` bumps and tags
- **An untagged build** is `<next patch>-dev+<sha>`, with `.dirty` when it has uncommitted changes

## Names that must not change
macOS ties permissions and secrets to these, so changing one loses them.

| What | Value |
|---|---|
| Bundle ID, signing identifier, and the secrets service of the config file at its usual path | `<prefix>.autono` (`dev` unless `BUNDLE_PREFIX` says) |
| Login items | macOS `<prefix>.autono.ui` and `<prefix>.autono.daemon`; Linux `autono-tray.desktop` and `autono-daemon.service`; Windows `autono-tray` and `autono-daemon` |
| Development signing identity | `Autonomator Dev`, so permissions survive a rebuild |

- **The app's names are in the binary, `install.sh` and the Makefile**, and a test fails when they differ

## Building another app
- **An app built on the engine runs this repository's Makefile and scripts**, at the version its `go.mod` pins, giving its own names, main package, templates and logo
- **The same frontends serve every app**: none has a name of its own. One that adds pages gives its own window program for macOS and another for Linux and Windows, each only its pages on our window
- **It has a Windows version** only if it has an `install.ps1`

## Releases
- **Built from a tag** by the release workflow, except the macOS app, which is built and signed in my macOS VM; or all of it on a Mac with `make publish`. Nothing is published unless every step passed, the install test included. The VM is an Intel one, so there it's an Intel build of the same commit that's install-tested
- **The macOS app keeps the previous release's signer**, or the release is refused: macOS drops every permission when it changes
- **What a release holds**, with a `SHA256SUMS` of it all, `install.sh` and `install.ps1`:

| Artifact | |
|---|---|
| `autonomator-<version>-macos.zip` | The app, for Apple silicon. Signed with a Developer ID and notarized when there is one, else with the same self-signed certificate each time |
| `autonomator-<version>-linux-<amd64\|arm64>.tar.gz` | The CLI, the tray and the window |
| `autonomator-<version>-windows-amd64.zip` | The same, unsigned |
| `autono-relay-<version>-linux-<amd64\|arm64>.tar.gz` | The relay and its examples |

- **Release notes** come from the version's line in `docs/Progress.md`, unless I give them, else from its commits
- **Homebrew**: a cask and a formula in a private tap, written by the release workflow

## Installing
- **One installer in each artifact** does every install, update and uninstall, whoever starts it: `install-app.sh`, or `install-app.ps1` on Windows. `install-app.sh` records an update it makes, so the app says it was updated
- **`install.sh` and `install.ps1`** find the latest release, verify it and run its installer. They can be piped from the web, and install a given version (`--version`) or a local artifact (`--from`)
- **Where it goes**: `~/Applications/Autonomator.app`, `~/.local/lib/autonomator`, or `%LOCALAPPDATA%\Programs\autonomator`, with `autono` linked into `~/.local/bin`, or on my `PATH` on Windows. No root or admin rights
- **A failed copy changes nothing**: the new app is copied beside the old one, then swapped
- **Login items**: LaunchAgents on macOS; a systemd user unit and an XDG autostart entry on Linux; Run values on Windows
- **A server** gets the CLI and the daemon's unit alone. It runs without a session only once lingering is on, which is mine to turn on; the installer gives the command
- **`--files-only`** writes the files and touches no service or secret
- **Uninstalling** removes the app, its link and its login items; `--purge` also the data folder, the logs and the secrets of the config file at its usual path, saying so when a locked keyring keeps some
- **Asks only at a terminal**: with `--yes`, or none to ask in, it chooses nothing and says to run `setup`
- **The relay** is installed by `install.sh --relay`, touching nothing of a core and setting up no service

## Building from a checkout
- **`make deps`, then `make install`** builds this machine's app and installs it with the same installer
- **The app declares every permission** a plugin, a program or a stream might ask for, and asks only when one does

## Updating
- **Public releases are read from GitHub's web pages**, never with a token. A renamed repository's redirect is followed
- **Private ones are read signed in to GitHub**: with `GH_TOKEN` or `GITHUB_TOKEN`, else with an account of the GitHub CLI that can read them. Tokens are never printed
- **Verified before anything of it runs**: its checksum, and on macOS its signature, the team that signed it when the app names one, and Apple's notarization.
- **Only a newer version**, and never two installs at once
- **When no release has a download for this machine**, `update` builds the checkout's newest tag, in a worktree of its own.
- **`update progress`** says what it's doing, and answers while the daemon restarts
- **Installs made by a Homebrew formula** are updated and removed with brew
