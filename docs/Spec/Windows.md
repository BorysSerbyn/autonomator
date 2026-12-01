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
| Secrets (`secrets`) | Windows Credential Manager (generic credentials, the service as the target's prefix) |
| File locks (`filelock`) | `LockFileEx` / `UnlockFileEx` (`golang.org/x/sys/windows`) |
| Start at login, start and stop (`loginitems`) | the scheduler and the tray as entries under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`; start and stop by PID file and process, as on Linux; `UIName` "tray app" |
| Starting the scheduler detached (`engine/detach`) | `DETACHED_PROCESS`, `CREATE_NEW_PROCESS_GROUP` and `CREATE_BREAKAWAY_FROM_JOB`, so it outlives the console and the frontend that started it |
| A program or an agent CLI and what it started (`procgroup`) | each run in a Job object (kill on close); stopping sends `CTRL_BREAK_EVENT` to its process group, then terminates the job after the grace period |
| Executables (`programs`, `templates`) | an executable is a file ending in one of `PATHEXT`'s extensions (`.exe`, `.cmd`, `.bat`, `.ps1` run through `powershell -File`), since Windows has no execute bit |
| The default `PATH` for programs (`programs/path`) | the user's and the system's `PATH` from the registry, so a scheduler started at login sees what a new terminal would |
| Opening a URL or file, showing a file (`cli/browser`) | `ShellExecute` "open"; `explorer /select,<file>` |
| Shell commands (`cli/shell`, the status line's command before mine) | `cmd /c` |
| Needed apps (`engine/apps`) | running: a process with that image name (`CreateToolhelp32Snapshot`); opening: `ShellExecute` on its path, minimised |
| Keeping awake (`sysenv/awake`) | `SetThreadExecutionState(ES_CONTINUOUS \| ES_SYSTEM_REQUIRED)` while a run lasts; fully awake: always, as Windows has no dark wake |
| Downloaded executables (`programs/quarantine`) | the `Zone.Identifier` stream removed from what I trusted |
| The scheduler's log (`cli/schedulerlog`) | the scheduler's own log file, as the tray's is (`frontend.log`), since there's no journal |
| Permissions (`sysenv/permissions`) | `unsupported`, as most are on Linux: Windows asks for none the app's plugins declare |
| Updates (`update`) | the asset `<app>-windows-amd64.zip`; unpacked with `archive/zip`; checked against `SHA256SUMS` as Linux's are (`verifyApp` does nothing, as on Linux); installed by the PowerShell installer, which renames the running `.exe` aside before putting the new one in place |
| Finding `claude` (`agent.FindClaude`) | `PATH`, then `%USERPROFILE%\.local\bin\claude.exe`, where Claude Code's native installer puts it without always adding it to `PATH`; its settings are `%USERPROFILE%\.claude\settings.json`, which `os.UserHomeDir` already gives |
| The status line command (`usage statusline install`) | quoted for PowerShell (`& '<path to procauto.exe>' usage statusline`), the shell Claude Code runs status line commands in on Windows |
| Building from source (`update/build`) | not offered on Windows |

Shared code that assumes Unix today, and changes with it:
- **Installing and uninstalling** run `bash <installer>` (`update.go`, `uninstallcmd.go`): the installer's interpreter comes from the per-OS file (`bash` or `powershell -NoProfile -ExecutionPolicy Bypass -File`)
- **Cancelling an MCP call's command** (`mcpserve.go`) sends `os.Interrupt`, which Windows doesn't deliver to another process: the per-OS interrupt (`CTRL_BREAK_EVENT` to its process group) replaces it
- **Atomic writes** (`atomicfile`) rename over a file a reader may have open, which Windows refuses (a sharing violation): the rename is tried again for up to a second
- **A plugin tried from a folder** (`plugintrial.go`) is linked with `os.Symlink`, which needs Developer Mode or admin rights on Windows: it's a directory junction there
- **Signals**: the CLI and the daemon stop on `os.Interrupt` (Ctrl+C, Ctrl+Break) and on the console closing; `SIGTERM` is never sent on Windows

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
- **Release asset**: `<app>-windows-amd64.zip` (the CLI, the tray, the windows app, icons, templates, `install.ps1`), in `SHA256SUMS`
- **Built on GitHub's `windows-latest` runner** in the Release workflow (MinGW-w64 for the windows app), **unsigned**, as Linux's releases are: what's installed is checked against `SHA256SUMS` from the release
- **Installing**: `install.ps1` (one command: `irm <url>/install.ps1 | iex`), per user: downloads the zip itself (so no browser marks it as from the web), checks it, unpacks it, clears any `Zone.Identifier` (`Unblock-File`), adds the CLI to my user `PATH`, makes a Start menu shortcut with the AppUserModelID, runs `setup`; `uninstall` removes all of it, `--purge` my config and data too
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
