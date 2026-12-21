Back to [[Home]]. See also: [[Spec/Requirements/Technical/Distribution|Technical: Distribution]].

# Developing

## Everyday
The same commands work on macOS and on Linux; what differs between them is in `scripts/host/` (see [[Spec/Requirements/Technical/Distribution#Building from a checkout|Building from a checkout]]).

```sh
make deps      # dev tools: the Brewfile on macOS; on Linux Go, shellcheck and the windows app's C libraries (dnf or apt, with sudo), and golangci-lint
make test      # Go tests, and autonomator-ui's Swift tests on macOS
make lint
make ci        # before pushing: tests, lint, the other OSes' builds, the tray's Linux and Windows builds, shellcheck, the Linux package (Docker), this machine's artifact's install test; in parallel, each step timed (build/timings.tsv)
make install   # build, install from this checkout and (re)start; CLI linked to ~/.local/bin (macOS: signed, into ~/Applications; Linux: its package, into ~/.local/lib)
make help      # everything else
```

autonomator-ui is macOS-only: on Linux, its tests are left to the CI workflow's macOS job, and its Swift lint to `make lint` on a Mac. Where a distribution's Go pins `GOTOOLCHAIN=local` (Fedora's does), `make` sets `auto`, so the Go version `go.mod` asks for is downloaded; to run `go` yourself there, `go env -w GOTOOLCHAIN=auto` once.

Development builds are signed with a self-signed certificate so macOS keeps permission grants across rebuilds: create it once as in [[Guides/Getting started#Building it from the checkout|Building it from the checkout]], or use another identity with `make install SIGN_IDENTITY="..."`. Build identifiers derive from `BUNDLE_PREFIX` (default `dev`); set your own reverse-DNS prefix with `make install BUNDLE_PREFIX=com.example`.

## Did it get more expensive to run?
Two commands compare this checkout's daemon with `origin/main`'s, and print each figure and whether it regressed (exiting 1 when one did). They're for before a merge that touches the engine, not part of CI:

```sh
make perf          # CPU, memory and disk, idle and under load: about 7 minutes
make perf-reads    # how long the status in full and the automations list take to answer, at rest and under load: about 2 minutes
make perf BASE=<commit> CANDIDATE=<commit>   # any two; CANDIDATE left out is the checkout as it is, uncommitted changes included
```

All they need is Docker or Podman, running (`CONTAINER=podman` picks it when both are there): both builds are made and measured in a `golang` container, which keeps Go's caches in the volumes `autonomator-perf-gomod` and `autonomator-perf-gocache` (`docker volume rm` them to free the space). What they set up, what they measure and when a figure has regressed are in [[Spec/Requirements/Technical/Distribution#Repository|Technical: Distribution]]; another read to time is a line in `tools/perf/reads.go`.

## The Linux windows app needs Docker
The Linux package's windows app (`autonomator-tray/windows`, Fyne) needs cgo against Linux's OpenGL, X11 and Wayland libraries, so `make package-linux` (and so `make ci` and `make publish`) builds it in a Docker container, for amd64 and arm64 alike: any Docker engine that runs Linux containers (OrbStack, Docker Desktop, Colima; on Linux, Docker itself), running. The first build makes the image (`scripts/linux-windows.Dockerfile`) and fills Go's caches (Docker volumes `autonomator-windows-gomod-go<version>` and `autonomator-windows-gocache-go<version>`, or the folder `LINUX_WINDOWS_GO_CACHE` names), a few minutes; later ones take seconds, and a binary built before from the same sources is copied from the user cache folder's `autonomator-build` (`~/Library/Caches` on macOS, `~/.cache` on Linux) without starting Docker (`NO_BUILD_CACHE=1` builds anyway). Without Docker, on Linux, `make package-linux LINUX_WINDOWS=native` builds it with this machine's libraries (`make deps` installs them), for this machine's architecture. The tray and the core stay CGO-free.

Its tests run with Fyne's headless test driver (`make test`), and lint builds it with cgo: on Linux against the libraries `make deps` installs. To look at its window without a Linux desktop, run a package's `bin/autonomator-windows '{"kind":"setup"}'` under Xvfb in a Linux VM.

The Windows version (experimental) is `make package-windows`: the core, `autonomator-start` and the tray cross-compiled (no cgo), and the windows app built for Windows in the same Docker image, with MinGW-w64 (`WINDOWS_APP=docker`; a path uses an `.exe` built elsewhere, as the Release workflow does with one built on `windows-latest`). CI only cross-compiles the core and the tray for Windows; the Release workflow runs `scripts/test-install.ps1` on `windows-latest` before publishing (the zip installed into a throwaway profile, used, updated over a running copy and uninstalled). To try it for real, a Windows 11 arm64 VM on the Mac (`~/vms/windows11/`: QEMU, headless, `start.sh`, `stop.sh`, `ssh.sh`, Git and Go inside) runs the amd64 build under emulation: copy the zip in (`scp` with the VM's key) and run `install.ps1 --from <zip>`; GUI programs run in the desktop session only, so start them there through an interactive scheduled task, and read the screen over VNC (`tools/vncshot.py`). The VM has no GPU driver: the windows app needs Mesa's `opengl32.dll` and `libgallium_wgl.dll` (`C:\Tools\mesa\x64`) beside it, with `GALLIUM_DRIVER=softpipe` (llvmpipe's JIT fails under x64 emulation on Arm).

## Releases
Versions come from git tags (`vX.Y.Z`); untagged builds are `X.Y.Z-dev+<sha>`. After `make ci`, `make release PART=major|minor|patch` tags HEAD; pushing the tag (`git push origin vX.Y.Z`) runs the Release workflow, which builds every artifact, signs the macOS app with the certificate in the repository's secrets, and publishes them as the tag's GitHub release with `install.sh` and `SHA256SUMS`. From my Mac instead (the fallback), `make publish SIGN_P12=<cert.p12> SIGN_P12_PASSWORD=…` (or `SIGN_IDENTITY=` an identity in my keychains) builds the signed macOS app (Apple silicon) and the Linux tarballs, runs the install test, pushes the tag and publishes them as its GitHub release, with `install.sh` (for the one-line install) and `SHA256SUMS`, through the first `gh` account that can push to the repository. `DRY_RUN=1` stops before pushing. It doesn't update a Homebrew tap. `make package` and `make package-linux LINUX_ARCH=…` build single artifacts; `scripts/test-install.sh <artifact>` installs one into a throwaway home, uses it and uninstalls it.

The GitHub Actions workflows (`.github/workflows/`): CI on every push, Release on a pushed tag, with the secrets below. CI runs on Linux (the core's and the tray's tests, cross-compiles, lint, the Linux package and its install test) and macOS (the Swift tests, the macOS package and its install test); its jobs restore what an earlier run compiled, so a run compiles what changed, and every test still runs (`-count=1`). A cache that changes with every commit goes through `.github/actions/build-cache` and `build-cache/save`, a SwiftPM build folder through `.github/actions/swiftpm-cache`, and anything else through `actions/cache`, keyed by what it's built from. Keep it, and `make ci`, as fast as they can be: a check that adds time must be worth it, done the fastest way that proves the same thing.

### One-time setup
Releases are signed with a self-signed certificate: create one (e.g. `openssl req -x509` with the `codeSigning` extended key usage) and export it with its key as a `.p12`, which `make publish` takes. Keep the `.p12` (in a password manager, with its password): a new certificate makes macOS ask for its grants again after the update, and GitHub never shows a secret back. The release workflow takes it as the repository secrets `SIGNING_CERT_P12_BASE64` (`base64 -i cert.p12`) and `SIGNING_CERT_PASSWORD`, or signs with a Developer ID and notarizes when one is set up (steps 1 to 3, the workflow only).

1. **Developer ID**: in an Apple Developer account, create a *Developer ID Application* certificate and export it with its key as a `.p12`. Put its team ID in `install.sh` (`TEAM_ID=`) and in `cmd/autono`'s `autonomator.App` (`TeamID`)
2. **Notarization**: in App Store Connect › Users and Access › Integrations, create an API key (Developer access) and download its `.p8`
3. **Repository secrets** (Settings › Secrets and variables › Actions): `APPLE_DEVELOPER_ID_P12_BASE64` (`base64 -i cert.p12`), `APPLE_DEVELOPER_ID_P12_PASSWORD`, `APPLE_API_KEY_P8_BASE64` (`base64 -i AuthKey_….p8`), `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`
4. **Homebrew tap** (optional): a repository named `homebrew-<something>`; set the variable `HOMEBREW_TAP_REPO` to it and the secret `HOMEBREW_TAP_TOKEN` to a fine-grained token that can write to it

## Building another app on it
Another app (its own name, CLI, plugins and templates) imports `core/` as a Go module: its main package calls `autonomator.Main` with an `autonomator.App`, its plugins implement `pluginapi` (and are tested with `pluginapi/plugintest`), and its tests run `Validate` on its `App` and `autonomator.CheckTemplates` on its templates. It builds with this repository's Makefile and scripts, as [[Spec/Requirements/Technical/Distribution|Technical: Distribution]] describes. Its bug reports go to the repository its `autonomator.App` names in `BugReports` (none when it's empty: report buttons then say to send the exported logs instead), and anyone who can see that repository sees them. Its releases are private unless its `autonomator.App` sets `PublicReleases` and its `install.sh` says `PUBLIC=1`: private ones are installed and updated with a GitHub sign-in, public ones with none. Its `install.sh` is this one with its own header (`REPO`, `TEAM_ID`, `NAME`, `COMMAND`, `FOLDER`, `PUBLIC`); publishing it takes `INSTALL_SH` pointing at it.
