Back to [[Home]]. See also: [[Spec/Scope|Scope]], [[Spec/Requirements/Technical/Technical Requirements|Technical Requirements]] (its Linux sections are the model for this one), [[Spec/Technical Decisions|Technical Decisions]].

The plan for procauto on Windows: what the Windows version is, where today's code falls short of it, and the order to build it in. It's the one page of the spec that describes what the app isn't yet; once the port lands, its requirements move into Technical Requirements' `## Windows` and the distribution pages, and this page goes. Apps built on the engine choose their own platforms: a Mac/Linux-only app keeps working as it does.

## What it is
- **The same three parts as on Linux**: the core and its CLI (`procauto.exe`), the tray (automator-tray, built for Windows) and the window app (automator-windows, Fyne), all through the CLI only, as on Linux
- **Windows 10 (1809 or later) and 11, amd64**; on arm64 Windows the same amd64 build runs under Windows' emulation, with no arm64 asset
- **Experimental**: the Windows version is offered as experimental in the guides and on its release asset
- **Installed per user**, with no admin rights: the app in `%LOCALAPPDATA%\Programs\<Folder>\`, its config and data where `os.UserConfigDir` and the core's layout put them (`%APPDATA%`), the CLI on my user `PATH`
- **Templates** name `windows` in `platforms` to be offered on Windows (`routines.Platforms` gains `windows`); one without `platforms` is offered everywhere, as now

## The core on Windows
Each per-OS piece gets a `_windows.go` file behind the interface it already has:

| Piece | Windows version |
|---|---|
| Secrets (`secrets`) | Windows Credential Manager: a generic credential per key, its target `<service>:<key>`; a value longer than a credential holds (2,560 bytes: some OAuth tokens are) is kept in parts (`<target>#1`, `#2`, …), the key's own credential saying how many |
| File locks (`filelock`) | `LockFileEx` / `UnlockFileEx` (`golang.org/x/sys/windows`) on one byte far past the file's end, so the lock never stops anyone reading the file |
| Start at login (`loginitems`) | the scheduler and the tray as values under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (`<command>-scheduler`, `<command>-tray`), which the installer writes; starting at login is whether `…\Explorer\StartupApproved\Run` has the value turned off, the list Task Manager's Startup apps shows and changes; `UIName` "tray app" |
| Starting and stopping the scheduler (`loginitems`) | the scheduler's Run value runs `<command> login-items start` through `automator-start.exe` (`core/cmd/automator-start`, a GUI-subsystem program beside the CLI that runs a command with no window), which starts `daemon` detached, its output appended to `scheduler.log` in the data folder; it runs while it holds the daemon lock; it's stopped through a named event (`Local\<bundle ID>.Scheduler.Stop.<hash of the lock's path>`), so its runs record how they ended, else (after 15 seconds) ended by the PID it writes to `scheduler.pid`; the tray and the windows app running from the app's folder are ended by process |
| Starting detached (`engine/detach`, `winproc`) | `CREATE_NEW_PROCESS_GROUP`, `CREATE_NO_WINDOW` and `CREATE_BREAKAWAY_FROM_JOB` (without the last in a job that refuses it), so it outlives the console and the frontend that started it, with a console of its own that's never shown, which what it starts shares |
| A program or an agent CLI and what it started (`procgroup`) | each run in a process group of its own (`CREATE_NEW_PROCESS_GROUP`); stopping sends `CTRL_BREAK_EVENT` to the group (killing at once one that shares no console with the app), then, after the grace period and once it has ended, terminates it and every process descended from it that started since (found by parent ID in a process snapshot) |
| Executables (`programs`, `templates`) | an executable is a file ending in one of `PATHEXT`'s extensions or `.ps1` (run through `powershell -NoProfile -ExecutionPolicy Bypass -File`), since Windows has no execute bit |
| A program's environment (`programs`) | `PATH` is the system's and the user's `PATH` from the registry, what a new terminal would get (the login shell's, for commands and the scheduler, is the same); besides `HOME` and `TMPDIR`, the variables Windows' own programs need (`SystemRoot`, `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`, `PATHEXT`, `TEMP`, …) as the app has them |
| Opening a URL or file, showing a file (`cli/browser`) | `ShellExecute` "open"; `explorer /select,<file>` |
| The status line's command before mine (`cli/shell`) | run as Claude Code runs status line commands on Windows: through Git Bash when it's installed (`CLAUDE_CODE_GIT_BASH_PATH`, else beside `git`), else PowerShell |
| Needed apps (`engine/apps`) | running: a process with that image name (`CreateToolhelp32Snapshot`); opening: `ShellExecute` on its path, minimised |
| Keeping awake (`sysenv/awake`) | `SetThreadExecutionState(ES_CONTINUOUS \| ES_SYSTEM_REQUIRED)` while a run lasts; fully awake: always, as Windows has no dark wake |
| Downloaded executables (`programs/quarantine`) | the `Zone.Identifier` stream removed from what I trusted |
| The scheduler's log (`cli/schedulerlog`) | `scheduler.log` in the data folder, which `login-items start` has it write, since there's no journal |
| Permissions (`sysenv/permissions`) | `unsupported`, as most are on Linux: Windows asks for none the app's plugins declare |
| Updates (`update`) | the asset `<folder>-<version>-windows-amd64.zip`, a tree like Linux's (`bin\<command>.exe`, `share\<folder>\templates`, `share\<folder>\install-app.ps1`); unpacked with `archive/zip`; checked against `SHA256SUMS` as Linux's are (`verifyApp` does nothing, as on Linux); installed by its `install-app.ps1`, which renames the running `.exe` aside before putting the new one in place |
| Finding `claude` (`agent.FindClaude`) | `PATH`, then `%USERPROFILE%\.local\bin\claude.exe`, where Claude Code's native installer puts it without always adding it to `PATH`; its settings are `%USERPROFILE%\.claude\settings.json`, which `os.UserHomeDir` already gives |
| The status line command (`usage statusline install`) | written so Git Bash and PowerShell (whichever Claude Code runs it in) read it the same: paths with forward slashes, unquoted (`C:/Users/me/AppData/Local/Programs/<folder>/bin/<command>.exe usage statusline`), as their short (8.3) names when they hold a space |
| Building from source (`update/build`) | not offered on Windows |

Shared code that assumes Unix today, and changes with it:
- **Installing and uninstalling** run `bash <installer>` (`update.go`, `uninstallcmd.go`): the installer's name and interpreter come from the per-OS file (`install-app.sh` through `bash`, or `install-app.ps1` through `powershell -NoProfile -ExecutionPolicy Bypass -File`)
- **Cancelling an MCP call's command** (`mcpserve.go`) sends `os.Interrupt`, which Windows doesn't deliver to another process: the per-OS interrupt (`procgroup.Interruptible`: `CTRL_BREAK_EVENT` to its process group on Windows, killing it when that can't reach it; `os.Interrupt` elsewhere, as before) replaces it
- **Atomic writes** (`atomicfile`) rename over a file a reader may have open, which Windows refuses (a sharing violation): the rename is tried again for up to a second
- **A plugin added from a folder** (`plugintrial.go`) is copied with its symlinks, and `os.Symlink` needs Developer Mode or admin rights on Windows: a symlink there is copied as what it points to
- **Signals**: the CLI and the daemon stop on `os.Interrupt` (Ctrl+C, Ctrl+Break) and on the console closing (Go delivers it as `SIGTERM`); the daemon, which shares no console with what stops it, also on its stop event

## automator-tray on Windows
- **The tray icon**: `fyne.io/systray` on Windows (a notification-area icon and its menu), with `.ico` icons made by `cmd/trayicons` beside the PNGs
- **Notifications**: Windows toast notifications, with the app's AppUserModelID set by its Start menu shortcut, a click and the Acknowledge button handled as on Linux; these replace `internal/desktop` (D-Bus) behind its interface
- **One per app**: a named mutex (`Local\<bundle ID>.Tray`) instead of the bus name, and `--open` through a named pipe (`\\.\pipe\<bundle ID>.Tray`)
- **Opening a URL**: `ShellExecute` instead of `xdg-open`
- **Screens**: in the windows app, else the CLI command in Windows Terminal (`wt`), else `cmd /k`
- **Its processes**: the windows app started detached (`DETACHED_PROCESS`); a CLI command it runs in a Job object, so none outlives the tray; its entry point a `main_windows.go`, built with `-H windowsgui` so no console opens

## automator-windows on Windows
- **Fyne runs as it does on Linux**: OpenGL through GLFW, built with cgo (MinGW-w64), with no console window (`-H windowsgui`)
- **One window**: the lock and the socket stay, in `%LOCALAPPDATA%\<bundle ID>\` (Go's `unix` sockets work on Windows 10 1803 and later); the lock is `LockFileEx` and replacing a holder terminates its process (`instance/lock_windows.go`)

## Distribution on Windows
- **Release asset**: `<folder>-<version>-windows-amd64.zip`, made by `make package-windows` (`scripts/package.sh windows`): `bin\<command>.exe`, `bin\automator-start.exe` (with the tray and the windows app beside it once they're built for Windows) and `share\<folder>\` (templates, `install-app.ps1`, `install.env`), in `SHA256SUMS`; the release carries `install.ps1` too
- **An app has a Windows version when it has an `install.ps1`** beside its `install.sh` (the Makefile's `INSTALL_PS1`): `make package-windows` needs one, and `scripts/publish.sh` packages Windows only for an app with one; an app built on the engine without one stays macOS and Linux
- **Built in the Release workflow, unsigned**, as Linux's releases are: the core cross-compiled on `ubuntu-latest` (it needs no cgo), its install tested on `windows-latest` (`scripts/test-install.ps1`) before publishing; what's installed is checked against `SHA256SUMS` from the release. The windows app (cgo, MinGW-w64) is built on `windows-latest`
- **Installing**: `install.ps1` (one command: `irm <url>/install.ps1 | iex`; with options, `& ([scriptblock]::Create((irm <url>/install.ps1))) --yes`), per user, taking install.sh's options: checks Claude Code (or Codex) as install.sh does, downloads the zip itself (so no browser marks it as from the web), checks it, unpacks it, clears any `Zone.Identifier` (`Unblock-File`), and runs the artifact's `install-app.ps1 install`, then offers `setup`
- **`install-app.ps1`** (the one `update` and `uninstall` run, taking install-app.sh's arguments): copies the app to `%LOCALAPPDATA%\Programs\<folder>` (`INSTALL_DIR`), beside it first so a failed copy changes nothing; `share\` is swapped whole and `bin\`'s files one by one, each in place (it may be running: the scheduler, the CLI running the update) renamed aside (`<name>.exe.old-<n>`) and removed by the next install; adds `bin\` to my user `PATH`; writes the Run values and (re)starts the scheduler; makes a Start menu shortcut with the AppUserModelID (with the tray); `uninstall` stops and removes all of it, the running CLI moved to the temp folder, and `--purge` my config, data and the app's credentials too. `--files-only` (or `PROCAUTO_INSTALL_FILES_ONLY=1`) touches only files
- **Install test** (`scripts/test-install.ps1`, in CI and the Release workflow): in a throwaway profile, files only: Claude Code's check, install, use, install again over a running daemon (an update), uninstall with `--purge`
- **Smart App Control**: where it's on (some clean installs of Windows 11), it blocks unsigned programs, so the app won't run; Getting started says so, and that turning it off is the way
- **Homebrew** stays macOS and Linux; Windows has no package manager entry to begin with

## Build order
1. **The core**: the table above and the shared-code changes, with `windows-latest` in CI running the core's tests (`GOOS=windows go test ./...`), and `internal/osboundary`'s test covering the new files
2. **Packaging**: `make package-windows`, `install.ps1`, the Release workflow's Windows job (unsigned at first), and updates from one release to the next
3. **The tray**: icon, menu, toasts, single instance, start at login
4. **The windows app**: its build on the runner and its lock; its screens need no change
5. **The guides**: Getting started's Windows install (and Smart App Control), Troubleshooting's Windows logs; then Scope's "No Windows support" becomes "experimental on Windows"
6. **On Windows itself**: in the test VM (below): install, setup with sign-ins, a routine on the `claude-code` backend, a hook, a program, notifications, start at login after a restart, and an update from one release to the next

## Testing on Windows
- **CI**: the core's and the tray's tests on GitHub's `windows-latest` runner on each push, beside `make ci`'s cross-compiles
- **A Windows 11 VM on my Mac**: Windows 11 arm64 under QEMU (HVF), headless, set up unattended, in `~/vms/windows11/` (`start.sh`, `stop.sh`, `ssh.sh`); driven over SSH, with Git for Windows and Go in it; its screen is read through VNC on localhost (QEMU's `screendump`), so the tray and the windows app can be looked at; the amd64 build runs there under emulation

## Decisions
These move to [[Spec/Technical Decisions|Technical Decisions]] when the port lands.
- **Unsigned releases, as Linux's**: Windows code signing has no simple route for me: Azure Artifact Signing (about $10 a month) is reported to have paused onboarding individual developers (Microsoft Q&A, March 2026), and an OV certificate lives on a hardware token no GitHub runner can hold. Installing through `install.ps1` keeps SmartScreen out of the way (it checks only what a browser marked as downloaded); Smart App Control can't be got round without signing, and the Windows version is experimental. Signing is added once Artifact Signing takes individuals again
- **amd64 only**: Windows on Arm runs amd64 programs under emulation, and the windows app's cgo build for arm64 would need a second toolchain (llvm-mingw) or runner
- **A local VM over a borrowed PC**: it's always there, scriptable over SSH, and can be reset; what it can't show (a real GPU's OpenGL, a native amd64 CPU) the CI runner and the first people trying it do
- **A hidden console over none for what starts detached**: a process started with `DETACHED_PROCESS` has no console, so each console program it starts (a routine's program, `claude`, the installer's commands) opens a console window of its own, and `CTRL_BREAK_EVENT` can't reach them; with `CREATE_NO_WINDOW` it has a console that's never shown, which they share
- **The scheduler started at login through `automator-start`**: `procauto.exe` is a console program, so started from the Run value it gets a console window of its own (and, its parent being Explorer, cobra takes it for a double-click and only says to run it from a terminal). `automator-start`, a tiny GUI program, opens none and runs `login-items start` with a console that's never shown. The tray, a GUI program too, could start it instead, but turning the tray off at login would then turn the scheduler off too; building the CLI itself as a GUI program would lose its output in terminals; `conhost --headless` is undocumented
- **A named event to stop the scheduler**: Windows has no signal another process can send it, and `CTRL_BREAK_EVENT` needs a console in common, which a detached daemon has with nothing; terminating it would cut its runs off unrecorded. The PID file is the fallback for one that doesn't stop
- **StartupApproved for starting at login**: deleting the Run value would lose what it runs (the installer writes it); StartupApproved is where Windows itself (Task Manager, Settings) turns a Run value off, so both show and change the same thing
- **The status line command as both shells read it**: Claude Code on Windows runs it through Git Bash when it's installed, else PowerShell, whose quoting has no form in common; an unquoted path with forward slashes reads the same in both, and a short (8.3) name has no spaces
- **Credentials in parts**: Credential Manager holds at most 2,560 bytes per credential, less than some OAuth tokens with their refresh tokens; the Keychain and the Secret Service have no such limit, so only the Windows store splits
- **A symlink in a plugin's folder copied as what it points to, not a junction**: a junction needs no rights, but holds an absolute path, which moving the staged copy into place would break; and junctions are only for folders
- **A process tree over a Job object for what a run started**: `os/exec` can't start a process inside a job (that needs it started suspended, put in the job, then resumed), and putting it in one after it starts misses what it starts at once; the descendants a snapshot shows, started since the run did, are what a job would hold, but for one whose parent has already exited
- **The core cross-compiled on Linux, tested on Windows**: it needs no cgo, so `make package-windows` runs where `make` and `zip` are (Linux, my Mac), and only the install test needs Windows; the windows app's cgo build is what needs the Windows runner
- **`bin\` replaced file by file, not swapped whole**: Windows won't rename or delete a running `.exe`'s folder, nor the `.exe` itself, but will rename the `.exe`; during an update the CLI running it and the scheduler are running
