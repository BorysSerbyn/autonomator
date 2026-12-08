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
# (`<COMMAND> login-items start` through bin\autonomator-start.exe, so no
# console window opens; it starts the daemon detached, with none either) and,
# when the app has one, the tray. Starting at login is kept as I
# chose it: Windows keeps that apart, in StartupApproved, which only
# `<COMMAND> login-items enable|disable` (and Task Manager) change.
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
$coreRel = "bin\$COMMAND.exe"
$trayRel = 'bin\autonomator-tray.exe'
$startRel = 'bin\autonomator-start.exe'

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
    foreach ($old in 'automator-start.exe', 'automator-tray.exe', 'automator-windows.exe') { Put-Aside (Join-Path $dest "bin\$old") }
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
        # Through autonomator-start (a GUI program), so logging on opens no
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

function Install-App {
    $link = $true
    if ($to) { $dest = $to; $link = $false } else { $dest = Join-Path $installDir $FOLDER }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null
    if ($root -ine $dest) {
        Stop-Items $dest
        Copy-App $root $dest
    }
    if ($link -and (System)) { Add-To-Path (Join-Path $dest 'bin') }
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
        # (its AppUserModelID and URL scheme: autonomator-tray's winshell.Register).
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
