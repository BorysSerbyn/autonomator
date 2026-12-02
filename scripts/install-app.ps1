# Installs or uninstalls the Windows app this script is part of (it sits in
# share\<FOLDER> of the app's tree, bin\<COMMAND>.exe beside share). Its
# install.env names the app (NAME, COMMAND, FOLDER) and its build. It's the
# Windows counterpart of install-app.sh: install.ps1, `<COMMAND> update` and
# `<COMMAND> uninstall` run it. Experimental (docs/Spec/Requirements/Technical/Distribution.md).
#
# Usage (options as install-app.sh takes them, so the CLI passes the same):
#   install-app.ps1 install [--to <path>]
#       Copies this app into place, adds its bin folder to my user PATH and
#       sets up and (re)starts the login items. --to replaces the app at
#       <path> instead (`update`), leaving PATH as it is.
#   install-app.ps1 uninstall [--purge] [--config <file>]
#       Stops and removes the login items, the PATH entry and this app;
#       --purge also the config, data (routines, history, logs) and secrets.
# Options:
#   --files-only (or AUTONO_INSTALL_FILES_ONLY=1): only files; never touches
#       the registry (PATH, Run), Credential Manager or running processes
#       (tests, packaging).
# Environment: INSTALL_DIR (default: %LOCALAPPDATA%\Programs).
#
# The login items are values under HKCU\...\CurrentVersion\Run: the scheduler
# (`<COMMAND> login-items start` through bin\automator-start.exe, so no
# console window opens; it starts the daemon detached, with none either) and,
# when the app has one, the tray. Starting at login is kept as I
# chose it: Windows keeps that apart, in StartupApproved, which only
# `<COMMAND> login-items enable|disable` (and Task Manager) change.
#
# An app that was renamed (install.env's FORMER_*) replaces an install made
# under its former names, as install-app.sh does: the one --to names (the
# former version's update), the one beside where this goes, or the one whose
# bin folder is on my PATH. Its scheduler and tray are stopped, this app put
# in place under its own name, `<COMMAND> migrate` run, and its Run and
# StartupApproved values (starting at login kept as I chose it), PATH entry,
# Start menu shortcut, toast registration and app removed. A former name
# left empty, or the same as the app's, was kept, and nothing derived from it
# moves: a rename of the name only replaces just the Start menu shortcut,
# the app's folder staying where it is. The app being installed is never
# taken for the former one.
#
# A running .exe can't be replaced or deleted on Windows, but can be renamed:
# each one in place is renamed aside (<name>.exe.old-<n>) before the new one
# goes in, and what's left aside is removed by the next install.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

# Native <script block>: runs a program, its stderr not an error to stop on
# (Windows PowerShell makes each line of a native command's redirected stderr
# one); what it prints to stdout, as text.
function Native([scriptblock]$run) {
    $ErrorActionPreference = 'Continue'
    return (& $run 2>$null | Out-String)
}

function Die([string]$msg) {
    [Console]::Error.WriteLine("install-app.ps1: $msg")
    exit 1
}

$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = (Resolve-Path (Join-Path $here '..\..')).Path
$cfg = @{}
foreach ($line in Get-Content -LiteralPath (Join-Path $here 'install.env')) {
    if ($line -match '^([A-Z_]+)=(.*)$') { $cfg[$Matches[1]] = $Matches[2].Trim().Trim('"') }
}
$NAME = $cfg.NAME; $COMMAND = $cfg.COMMAND; $FOLDER = $cfg.FOLDER; $VERSION = $cfg.VERSION
$UI_LABEL = $cfg.UI_LABEL; $SCHED_LABEL = $cfg.SCHED_LABEL; $KEYCHAIN_SERVICE = $cfg.KEYCHAIN_SERVICE; $BUNDLE_ID = $cfg.BUNDLE_ID
$URL_SCHEME = $cfg.URL_SCHEME
# The former names (empty: the app was never renamed), and what derives from them.
function Cfg([string]$key) { if ($cfg.ContainsKey($key)) { return [string]$cfg[$key] } else { return '' } }
$FORMER_NAME = Cfg 'FORMER_NAME'; $FORMER_COMMAND = Cfg 'FORMER_COMMAND'; $FORMER_FOLDER = Cfg 'FORMER_FOLDER'
$FORMER_BUNDLE_ID = Cfg 'FORMER_BUNDLE_ID'; $FORMER_UI_LABEL = Cfg 'FORMER_UI_LABEL'; $FORMER_SCHED_LABEL = Cfg 'FORMER_SCHED_LABEL'
$FORMER_URL_SCHEME = Cfg 'FORMER_URL_SCHEME'
# One the same as the app's own was kept: empty.
if ($FORMER_NAME -eq $NAME) { $FORMER_NAME = '' }
if ($FORMER_COMMAND -eq $COMMAND) { $FORMER_COMMAND = '' }
if ($FORMER_FOLDER -eq $FOLDER) { $FORMER_FOLDER = '' }
if ($FORMER_BUNDLE_ID -eq $BUNDLE_ID) { $FORMER_BUNDLE_ID = '' }
if ($FORMER_UI_LABEL -eq $UI_LABEL) { $FORMER_UI_LABEL = '' }
if ($FORMER_SCHED_LABEL -eq $SCHED_LABEL) { $FORMER_SCHED_LABEL = '' }
if ($FORMER_URL_SCHEME -eq $URL_SCHEME) { $FORMER_URL_SCHEME = '' }
$renamed = [bool]($FORMER_NAME -or $FORMER_COMMAND -or $FORMER_FOLDER)
$formerName = if ($FORMER_NAME) { $FORMER_NAME } else { $NAME }
$coreRel = "bin\$COMMAND.exe"
$formerCoreRel = if ($FORMER_COMMAND) { "bin\$FORMER_COMMAND.exe" } else { $coreRel }
$trayRel = 'bin\automator-tray.exe'
$startRel = 'bin\automator-start.exe'

$action = ''
if ($args.Count -gt 0) { $action = [string]$args[0] }
$to = ''; $purge = $false; $config = ''; $filesOnly = ($env:AUTONO_INSTALL_FILES_ONLY -eq '1')
for ($i = 1; $i -lt $args.Count; $i++) {
    switch ([string]$args[$i]) {
        '--to' { $i++; $to = [string]$args[$i] }
        '--purge' { $purge = $true }
        '--config' { $i++; $config = [string]$args[$i] }
        '--files-only' { $filesOnly = $true }
        default { Die "unknown option $($args[$i])" }
    }
}
$installDir = if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs' }

$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$approvedKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'

function System { -not $filesOnly }

# Clear-Aside <dir>: removes what earlier installs renamed aside, where it's
# no longer running.
function Clear-Aside([string]$dir) {
    if (-not (Test-Path -LiteralPath $dir)) { return }
    Get-ChildItem -LiteralPath $dir -Recurse -File -Filter '*.old-*' -ErrorAction SilentlyContinue |
        ForEach-Object { Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue }
}

# Put-Aside <file>: the file renamed out of the way (it may be running).
function Put-Aside([string]$file) {
    if (-not (Test-Path -LiteralPath $file)) { return }
    try {
        Remove-Item -LiteralPath $file -Force
    } catch {
        $n = 1
        while (Test-Path -LiteralPath "$file.old-$n") { $n++ }
        Rename-Item -LiteralPath $file -NewName ((Split-Path -Leaf $file) + ".old-$n")
    }
}

# Stop-Items <app>: the scheduler and the frontends running from <app> stopped.
function Stop-Items([string]$app) {
    if (-not (System)) { return }
    $core = Join-Path $app $coreRel
    if (Test-Path -LiteralPath $core) {
        Native { & $core login-items stop } | Out-Null
    }
}

# Copy-App <from> <dest>: the app at <from> copied over the one at <dest>.
# It's copied beside it first (<dest>.new), so a copy that fails (a full
# disk) changes nothing; then share\ is swapped whole and bin\'s files one by
# one, those in place renamed aside.
function Copy-App([string]$from, [string]$dest) {
    $new = "$dest.new"
    if (Test-Path -LiteralPath $new) { Remove-Item -LiteralPath $new -Recurse -Force }
    try {
        Copy-Item -LiteralPath $from -Destination $new -Recurse -Force
    } catch {
        if (Test-Path -LiteralPath $new) { Remove-Item -LiteralPath $new -Recurse -Force -ErrorAction SilentlyContinue }
        Die "couldn't put $NAME $VERSION in place at ${dest}: the app there is left as it was ($($_.Exception.Message))"
    }
    if (-not (Test-Path -LiteralPath $dest)) {
        Rename-Item -LiteralPath $new -NewName (Split-Path -Leaf $dest)
        return
    }
    Clear-Aside (Join-Path $dest 'bin')
    foreach ($dir in Get-ChildItem -LiteralPath $new -Directory) {
        $target = Join-Path $dest $dir.Name
        if ($dir.Name -eq 'bin') {
            New-Item -ItemType Directory -Force -Path $target | Out-Null
            foreach ($f in Get-ChildItem -LiteralPath $dir.FullName -File) {
                $t = Join-Path $target $f.Name
                Put-Aside $t
                Move-Item -LiteralPath $f.FullName -Destination $t
            }
        } else {
            if (Test-Path -LiteralPath $target) { Remove-Item -LiteralPath $target -Recurse -Force }
            Move-Item -LiteralPath $dir.FullName -Destination $target
        }
    }
    Remove-Item -LiteralPath $new -Recurse -Force -ErrorAction SilentlyContinue
}

# User-Path: my user PATH as the registry holds it (unexpanded).
function User-Path {
    $key = Get-Item -LiteralPath 'HKCU:\Environment'
    return [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
}

# Set-User-Path <value>: my user PATH set, and running programs told.
function Set-User-Path([string]$value) {
    Set-ItemProperty -LiteralPath 'HKCU:\Environment' -Name Path -Value $value -Type ExpandString
    # Setting a variable through .NET broadcasts WM_SETTINGCHANGE, so new
    # terminals see the change; this one is set and removed at once.
    [Environment]::SetEnvironmentVariable('AUTONO_PATH_CHANGED', '1', 'User')
    [Environment]::SetEnvironmentVariable('AUTONO_PATH_CHANGED', $null, 'User')
}

function Add-To-Path([string]$bin) {
    $parts = @((User-Path) -split ';' | Where-Object { $_ -ne '' })
    if ($parts | Where-Object { $_.TrimEnd('\') -ieq $bin.TrimEnd('\') }) { return }
    Set-User-Path (($parts + $bin) -join ';')
}

function Remove-From-Path([string]$bin) {
    $parts = @((User-Path) -split ';' | Where-Object { $_ -ne '' })
    $kept = @($parts | Where-Object { $_.TrimEnd('\') -ine $bin.TrimEnd('\') })
    if ($kept.Count -ne $parts.Count) { Set-User-Path ($kept -join ';') }
}

# Login-Items <app>: the Run values for the app at <app>, and the scheduler
# (re)started.
function Login-Items([string]$app) {
    $core = Join-Path $app $coreRel
    if (System) {
        New-Item -Path $runKey -Force | Out-Null
        # Through automator-start (a GUI program), so logging on opens no
        # console window: the CLI is a console program.
        Set-ItemProperty -LiteralPath $runKey -Name $SCHED_LABEL -Value "`"$(Join-Path $app $startRel)`" `"$core`" login-items start"
        $tray = Join-Path $app $trayRel
        if ($UI_LABEL -and (Test-Path -LiteralPath $tray)) {
            Set-ItemProperty -LiteralPath $runKey -Name $UI_LABEL -Value "`"$tray`""
        }
        Native { & $core login-items start } | Out-Null
        if ($LASTEXITCODE -ne 0) {
            [Console]::Error.WriteLine("The scheduler didn't start: ``$COMMAND login-items start`` says why.")
        }
        # The scheduler first: opening the app starts it if it isn't running,
        # which mustn't race the start above.
        if (Test-Path -LiteralPath $tray) {
            Set-Shortcut $app $tray
            Start-Process -FilePath $tray
            Write-Output "Login item: $UI_LABEL (the tray; started)"
        }
    }
    Write-Output "Login item: $SCHED_LABEL (scheduler log: $COMMAND paths shows the data folder; scheduler.log there)"
}

# Shortcut-Path: the app's Start menu shortcut.
function Shortcut-Path { Join-Path ([Environment]::GetFolderPath('Programs')) "$NAME.lnk" }

# Set-Shortcut <app> <tray>: the Start menu shortcut, which opens the app
# (the tray with --open: the running one opens a window, or it starts).
function Set-Shortcut([string]$app, [string]$tray) {
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut((Shortcut-Path))
    $link.TargetPath = $tray
    $link.Arguments = '--open'
    $link.WorkingDirectory = Split-Path -Parent $tray
    $link.IconLocation = (Join-Path $app "share\$FOLDER\tray\app.ico") + ',0'
    $link.Description = $NAME
    $link.Save()
}

# Find-Former <dest>: the app installed under the former names, if any: the
# one beside <dest>, else the one whose bin folder is on my PATH; none when
# the folder name was kept (it's <dest>).
function Find-Former([string]$dest) {
    if (-not $FORMER_FOLDER) { return '' }
    $exe = $formerCoreRel
    $app = Join-Path (Split-Path -Parent $dest) $FORMER_FOLDER
    if (Test-Path -LiteralPath (Join-Path $app $exe)) { return $app }
    if (System) {
        foreach ($bin in ((User-Path) -split ';')) {
            if (-not $bin) { continue }
            $app = Split-Path -Parent ([Environment]::ExpandEnvironmentVariables($bin).TrimEnd('\'))
            if ($app -and (Split-Path -Leaf $app) -ieq $FORMER_FOLDER -and (Test-Path -LiteralPath (Join-Path $app $exe))) { return $app }
        }
    }
    return ''
}

# Former-Data: the data folder the former version kept, when it's still a
# folder (not the junction the move leaves).
function Former-Data {
    if (-not $FORMER_FOLDER) { return '' }
    $dir = Join-Path $env:APPDATA $FORMER_FOLDER
    $item = Get-Item -LiteralPath $dir -Force -ErrorAction SilentlyContinue
    if ($item -and $item.PSIsContainer -and -not ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { return $dir }
    return ''
}

# Stop-Former <app>: the former scheduler and tray stopped.
function Stop-Former([string]$app) {
    if (-not (System)) { return }
    $core = Join-Path $app $formerCoreRel
    if (Test-Path -LiteralPath $core) { Native { & $core login-items stop } | Out-Null }
}

# Replace-Former <dest> <former>: the former install replaced by the app at
# <dest>: `migrate` run (when there's a former app or data folder), its
# login items' values moved, its PATH entry, shortcut, toast registration
# and app removed.
function Replace-Former([string]$dest, [string]$former) {
    if (-not $renamed) { return }
    if ($former -and $former.TrimEnd('\') -ieq $dest.TrimEnd('\')) { $former = '' }
    if ($former -or (Former-Data)) {
        Write-Output "Moving $formerName's data, secrets and links to ${NAME}:"
        $migrateArgs = @('migrate')
        if ($filesOnly) { $migrateArgs += '--files-only' }
        if ($former) { $migrateArgs += @('--former-app', $former) }
        $core = Join-Path $dest $coreRel
        $ErrorActionPreference = 'Continue'
        & $core @migrateArgs 2>&1 | ForEach-Object { Write-Output "$_" }
        if ($LASTEXITCODE -ne 0) {
            [Console]::Error.WriteLine("Note: some of $formerName's install couldn't be moved (above); ``$COMMAND migrate`` tries again.")
        }
        $ErrorActionPreference = 'Stop'
    }
    if (System) {
        New-Item -Path $approvedKey -Force | Out-Null
        foreach ($pair in @(@($FORMER_SCHED_LABEL, $SCHED_LABEL), @($FORMER_UI_LABEL, $UI_LABEL))) {
            $old = $pair[0]; $new = $pair[1]
            if (-not $old) { continue }
            # Starting at login as I chose it (StartupApproved) for the former item.
            $approved = (Get-ItemProperty -LiteralPath $approvedKey -ErrorAction SilentlyContinue).PSObject.Properties[$old]
            if ($approved -and $new) { Set-ItemProperty -LiteralPath $approvedKey -Name $new -Value $approved.Value -Type Binary }
            Remove-ItemProperty -LiteralPath $runKey -Name $old -ErrorAction SilentlyContinue
            Remove-ItemProperty -LiteralPath $approvedKey -Name $old -ErrorAction SilentlyContinue
        }
        if ($former) { Remove-From-Path (Join-Path $former 'bin') }
        if ($FORMER_NAME) { Remove-Item -LiteralPath (Join-Path ([Environment]::GetFolderPath('Programs')) "$FORMER_NAME.lnk") -ErrorAction SilentlyContinue }
        if ($FORMER_BUNDLE_ID) { Remove-Item -LiteralPath "HKCU:\Software\Classes\AppUserModelId\$FORMER_BUNDLE_ID" -Recurse -ErrorAction SilentlyContinue }
        if ($FORMER_URL_SCHEME) { Remove-Item -LiteralPath "HKCU:\Software\Classes\$FORMER_URL_SCHEME" -Recurse -ErrorAction SilentlyContinue }
    }
    if ($former -and (Test-Path -LiteralPath $former)) {
        # The former CLI may be running (its update runs this): moved out to
        # the temp folder, which Windows cleans.
        foreach ($exe in Get-ChildItem -LiteralPath (Join-Path $former 'bin') -File -ErrorAction SilentlyContinue) {
            try {
                Remove-Item -LiteralPath $exe.FullName -Force
            } catch {
                Move-Item -LiteralPath $exe.FullName -Destination (Join-Path $env:TEMP ("$($exe.Name)." + [guid]::NewGuid() + '.old')) -ErrorAction SilentlyContinue
            }
        }
        Remove-Item -LiteralPath $former -Recurse -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $former) {
            [Console]::Error.WriteLine("Note: $former couldn't be removed whole (a file in it is in use): remove it once $formerName has stopped.")
        } else {
            Write-Output "Replaced $formerName ($former)."
        }
    }
}

function Install-App {
    $link = $true; $former = ''
    if ($to) {
        $dest = $to; $link = $false
        # The former version's update replaces its own app (--to): this one
        # goes beside it, under its own name, on PATH, and replaces it.
        if ($FORMER_FOLDER -and (Split-Path -Leaf $to.TrimEnd('\')) -ieq $FORMER_FOLDER) {
            $former = $to; $dest = Join-Path (Split-Path -Parent $to.TrimEnd('\')) $FOLDER; $link = $true
        }
    } else { $dest = Join-Path $installDir $FOLDER }
    if (-not $former) { $former = Find-Former $dest }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null
    if ($former) { Stop-Former $former }
    if ($root -ine $dest) {
        Stop-Items $dest
        Copy-App $root $dest
    }
    if ($link -and (System)) { Add-To-Path (Join-Path $dest 'bin') }
    Replace-Former $dest $former
    Login-Items $dest
    Write-Output "Installed $NAME ${VERSION}: $dest"
    if ($link) { Write-Output ("CLI: " + (Join-Path $dest $coreRel)) }
}

# Remove-Secrets: the app's credentials (targets "<service>:…") removed from
# Credential Manager; says when some are left.
function Remove-Secrets {
    Add-Type -Namespace Autono -Name Cred -MemberDefinition @'
[DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
public static extern bool CredEnumerateW(string filter, int flags, out int count, out IntPtr creds);
[DllImport("advapi32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
public static extern bool CredDeleteW(string target, int type, int flags);
[DllImport("advapi32.dll")]
public static extern void CredFree(IntPtr buffer);
public static string[] Targets(string filter) {
    int count; IntPtr creds;
    if (!CredEnumerateW(filter, 0, out count, out creds)) return new string[0];
    var targets = new string[count];
    for (int i = 0; i < count; i++) {
        IntPtr cred = Marshal.ReadIntPtr(creds, i * IntPtr.Size);
        // CREDENTIALW: Flags, Type (4 bytes each), then TargetName.
        targets[i] = Marshal.PtrToStringUni(Marshal.ReadIntPtr(cred, 8));
    }
    CredFree(creds);
    return targets;
}
'@
    $filter = "${KEYCHAIN_SERVICE}:*"
    foreach ($t in [Autono.Cred]::Targets($filter)) { [void][Autono.Cred]::CredDeleteW($t, 1, 0) }
    if ([Autono.Cred]::Targets($filter).Count -gt 0) {
        [Console]::Error.WriteLine("Some of the app's secrets ($KEYCHAIN_SERVICE) couldn't be removed: remove them in Credential Manager (Windows Credentials).")
    } else {
        Write-Output "Removed the app's secrets ($KEYCHAIN_SERVICE)"
    }
}

function Uninstall-App {
    $core = Join-Path $root $coreRel
    if (-not (Test-Path -LiteralPath $core)) { Die "$root isn't an installed $NAME (no $coreRel): nothing removed" }
    Stop-Items $root
    if (System) {
        foreach ($label in @($SCHED_LABEL, $UI_LABEL)) {
            if (-not $label) { continue }
            Remove-ItemProperty -LiteralPath $runKey -Name $label -ErrorAction SilentlyContinue
            Remove-ItemProperty -LiteralPath $approvedKey -Name $label -ErrorAction SilentlyContinue
        }
        Remove-From-Path (Join-Path $root 'bin')
        # The Start menu shortcut, and what the tray registers for its toasts
        # (its AppUserModelID and URL scheme: automator-tray's winshell.Register).
        Remove-Item -LiteralPath (Shortcut-Path) -ErrorAction SilentlyContinue
        Remove-Item -LiteralPath "HKCU:\Software\Classes\AppUserModelId\$BUNDLE_ID" -Recurse -ErrorAction SilentlyContinue
        if ($URL_SCHEME) { Remove-Item -LiteralPath "HKCU:\Software\Classes\$URL_SCHEME" -Recurse -ErrorAction SilentlyContinue }
    }
    if ($purge) {
        $pathsArgs = @()
        if ($config) { $pathsArgs = @('--config', $config) }
        $data = (Native { & $core @pathsArgs paths --json } | ConvertFrom-Json).data
        if ($data -and (Test-Path -LiteralPath $data)) {
            Write-Output "Removing $data"
            Remove-Item -LiteralPath $data -Recurse -Force
        }
        # The junction the move from the former names left to it.
        if ($data -and $FORMER_FOLDER) {
            $junction = Join-Path (Split-Path -Parent $data) $FORMER_FOLDER
            $item = Get-Item -LiteralPath $junction -Force -ErrorAction SilentlyContinue
            if ($item -and ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { $item.Delete() }
        }
        if (System) { Remove-Secrets }
    }
    # The CLI running this (`uninstall`) can't be deleted, but can be moved
    # out of the folder: to the temp folder, which Windows cleans.
    foreach ($exe in Get-ChildItem -LiteralPath (Join-Path $root 'bin') -File -ErrorAction SilentlyContinue) {
        try {
            Remove-Item -LiteralPath $exe.FullName -Force
        } catch {
            Move-Item -LiteralPath $exe.FullName -Destination (Join-Path $env:TEMP ("$($exe.Name)." + [guid]::NewGuid() + '.old'))
        }
    }
    Remove-Item -LiteralPath $root -Recurse -Force
    Write-Output "Uninstalled $NAME $VERSION."
}

switch ($action) {
    'install' { Install-App }
    'uninstall' { Uninstall-App }
    default { Die 'usage: install-app.ps1 install [--to <path>] | uninstall [--purge] [--config <file>]' }
}
