# Installs a Windows release artifact into a throwaway profile with
# install.ps1, uses it, installs it again over a running copy (as an update
# does), and uninstalls it with --purge, checking each step. For an app that
# was renamed (FORMER_* in the artifact's install.env), the first install
# replaces one made under the former names, its data moved. A rename of the
# name only (the artifact's install.env given FORMER_NAME alone, or with the
# other former names the same as its own) updates the app where it is,
# nothing of it taken for a former install. Files only: it
# never touches the registry (PATH, Run), Credential Manager or the
# scheduler, so it's safe on a machine with a real install.
# Usage: powershell -File scripts/test-install.ps1 <artifact.zip>
# INSTALL_PS1 is the app's installer (default: this repo's install.ps1).
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

$artifact = (Resolve-Path -LiteralPath $args[0]).Path
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$installer = if ($env:INSTALL_PS1) { $env:INSTALL_PS1 } else { Join-Path $repo 'install.ps1' }
$vars = @{}
foreach ($line in Get-Content -LiteralPath $installer) {
    if ($line -match '^\$([A-Z_]+)\s*=\s*''(.*)''\s*$') { $vars[$Matches[1]] = $Matches[2] }
}
$command = $vars.COMMAND; $folder = $vars.FOLDER; $claudeMin = $vars.CLAUDE_CODE_MIN
if (-not $command -or -not $folder -or -not $claudeMin) { throw "test-install: $installer doesn't name the app" }

function Fail([string]$msg) { throw "test-install: $msg" }

# A profile with a space and an & in its path, as paths in login items and
# the status line must survive.
$sandbox = Join-Path ([IO.Path]::GetTempPath()) ("$command-install-test-" + [guid]::NewGuid())
$home_ = Join-Path $sandbox 'home & dir'
New-Item -ItemType Directory -Force -Path (Join-Path $home_ 'AppData\Roaming'), (Join-Path $home_ 'AppData\Local') | Out-Null
$env:USERPROFILE = $home_
$env:APPDATA = Join-Path $home_ 'AppData\Roaming'
$env:LOCALAPPDATA = Join-Path $home_ 'AppData\Local'
$env:AUTONO_INSTALL_FILES_ONLY = '1'
Remove-Item Env:\INSTALL_DIR -ErrorAction SilentlyContinue

# Run-Installer <args>: install.ps1 in a PowerShell of its own; its output
# and whether it succeeded.
function Run-Installer([string[]]$installArgs) {
    # Its stderr is output here, not an error to stop on (Windows PowerShell
    # makes each line of a native command's stderr an error record).
    $ErrorActionPreference = 'Continue'
    # Each line as written (an error record as its text, not wrapped to the
    # console's width).
    $out = (& powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer @installArgs 2>&1 |
        ForEach-Object { "$_" }) -join "`n"
    return @{ ok = ($LASTEXITCODE -eq 0); out = $out }
}

$path = $env:Path
try {
    Copy-Item -LiteralPath $artifact -Destination $sandbox
    $zip = Join-Path $sandbox (Split-Path -Leaf $artifact)
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zip).Hash.ToLower()
    Set-Content -LiteralPath (Join-Path $sandbox 'SHA256SUMS') -Value "$hash  $(Split-Path -Leaf $zip)"

    # Claude Code, as a stand-in reporting a version: the real one never runs.
    function Fake-Claude([string]$dir, [string]$version) {
        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        Set-Content -LiteralPath (Join-Path $dir 'claude.cmd') -Value "@echo $version (Claude Code)"
    }
    $parts = $claudeMin.Split('.')
    $older = "$($parts[0]).$($parts[1]).$([int]$parts[2] - 1)"

    # With --yes, a new install asks for no backend and checks none.
    Fake-Claude (Join-Path $sandbox 'claude-old') $older
    $env:Path = (Join-Path $sandbox 'claude-old') + ";$path"

    # An install made under the former names, when the app had some: the
    # artifact's own tree under them, with its data.
    $unpacked = Join-Path $sandbox 'unpacked'
    Expand-Archive -LiteralPath $zip -DestinationPath $unpacked
    $env_ = @{}
    foreach ($line in Get-Content -LiteralPath (Get-ChildItem -LiteralPath $unpacked -Recurse -Filter install.env | Select-Object -First 1).FullName) {
        if ($line -match '^([A-Z_]+)=(.*)$') { $env_[$Matches[1]] = $Matches[2].Trim().Trim('"') }
    }
    $formerCommand = if ($env_.ContainsKey('FORMER_COMMAND')) { $env_.FORMER_COMMAND } else { '' }
    if ($formerCommand) {
        $formerApp = Join-Path $env:LOCALAPPDATA "Programs\$($env_.FORMER_FOLDER)"
        Copy-Item -LiteralPath (Get-ChildItem -LiteralPath $unpacked -Directory | Select-Object -First 1).FullName -Destination $formerApp -Recurse
        Rename-Item -LiteralPath (Join-Path $formerApp "bin\$command.exe") -NewName "$formerCommand.exe"
        $formerData = Join-Path $env:APPDATA $env_.FORMER_FOLDER
        New-Item -ItemType Directory -Force -Path $formerData | Out-Null
        Set-Content -LiteralPath (Join-Path $formerData 'config.yaml') -Value "settings:`n  history.retention-days: 41"
    }

    Write-Output '--- install'
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "install failed: $($r.out)" }
    $app = Join-Path $env:LOCALAPPDATA "Programs\$folder"
    if ($formerCommand) {
        if (Test-Path -LiteralPath $formerApp) { Fail "the former install is still there: $($r.out)" }
        $item = Get-Item -LiteralPath $formerData -Force -ErrorAction SilentlyContinue
        if (-not $item -or -not ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { Fail "the former data folder wasn't moved (no junction left): $($r.out)" }
        $kept = & (Join-Path $app "bin\$command.exe") settings get history.retention-days | Out-String
        if ($kept -notmatch '41') { Fail "the former settings weren't kept: $kept $($r.out)" }
    }
    $cli = Join-Path $app "bin\$command.exe"
    if (-not (Test-Path -LiteralPath $cli)) { Fail "no CLI at $cli" }
    if ((& $cli settings get llm.backend --json | Out-String) -notmatch '"isDefault":\s*true') { Fail "--yes chose a backend: $($r.out)" }

    Write-Output '--- the backend set: checked on reinstalling'
    & $cli settings set llm.backend claude-code | Out-Null
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if ($r.ok) { Fail "Claude Code $older, older than $claudeMin, was accepted" }
    if ($r.out -notmatch [regex]::Escape("the claude-code backend needs Claude Code $claudeMin or later, and yours is $older")) { Fail "Claude Code $older was refused without saying so: $($r.out)" }
    Fake-Claude (Join-Path $sandbox 'claude-new') "$($parts[0]).$([int]$parts[1] + 1).0"
    $env:Path = (Join-Path $sandbox 'claude-new') + ";$path"
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok -or $r.out -notmatch 'Claude Code [0-9.]+ OK') { Fail "reinstalling on claude-code failed: $($r.out)" }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\automator-start.exe'))) { Fail 'no automator-start beside the CLI (it starts the scheduler at login)' }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\automator-tray.exe'))) { Fail 'no tray beside the CLI' }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\automator-windows.exe'))) { Fail 'no windows app beside the CLI' }
    foreach ($icon in 'app.ico', 'app.png', 'status-green-dim.png') {
        if (-not (Test-Path -LiteralPath (Join-Path $app "share\$folder\tray\$icon"))) { Fail "the tray's icons lack $icon" }
    }

    Write-Output '--- use'
    & $cli version
    if ($LASTEXITCODE -ne 0) { Fail 'version failed' }
    $paths = & $cli paths --json | Out-String | ConvertFrom-Json
    if (-not $paths.data.StartsWith($home_)) { Fail "paths outside the sandbox profile: $($paths.data)" }
    if (-not (Test-Path -LiteralPath $paths.templates)) { Fail "no templates folder at $($paths.templates)" }
    & $cli templates list --all | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'templates list failed' }
    & $cli settings set history.retention-days 30 | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'settings set failed' }
    $status = & $cli login-items status --json | Out-String | ConvertFrom-Json
    if ($status.installed) { Fail 'a files-only install wrote login items' }

    Write-Output '--- install over a running copy (an update)'
    $running =Start-Process -FilePath $cli -ArgumentList 'daemon' -PassThru -WindowStyle Hidden
    Start-Sleep -Seconds 2
    if ($running.HasExited) { Fail "a daemon to update over didn't keep running (exit $($running.ExitCode))" }
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "installing over a running copy failed: $($r.out)" }
    if (-not (Get-ChildItem -LiteralPath (Join-Path $app 'bin') -Filter "$command.exe.old-*")) { Fail 'the running CLI wasn''t put aside' }
    & $cli version | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'the CLI put in place over a running one doesn''t run' }
    Stop-Process -Id $running.Id -Force
    $running.WaitForExit()
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "installing again failed: $($r.out)" }
    if (Get-ChildItem -LiteralPath (Join-Path $app 'bin') -Filter '*.old-*') { Fail 'what was put aside wasn''t cleared once it stopped' }
    if (Test-Path -LiteralPath "$app.new") { Fail "an install left $app.new" }

    Write-Output '--- a rename of the name only'
    $formerEnvs = @(
        @('FORMER_NAME="Old Name"'),
        @('FORMER_NAME="Old Name"', "FORMER_COMMAND=$command", "FORMER_FOLDER=$folder", "FORMER_BUNDLE_ID=$($env_.BUNDLE_ID)",
            "FORMER_UI_LABEL=$($env_.UI_LABEL)", "FORMER_SCHED_LABEL=$($env_.SCHED_LABEL)", "FORMER_URL_SCHEME=$($env_.URL_SCHEME)"))
    foreach ($formerEnv in $formerEnvs) {
        $tree = Join-Path $sandbox 'renamed'
        Remove-Item -LiteralPath $tree -Recurse -Force -ErrorAction SilentlyContinue
        Copy-Item -LiteralPath (Get-ChildItem -LiteralPath $unpacked -Directory | Select-Object -First 1).FullName -Destination $tree -Recurse
        $envFile = (Get-ChildItem -LiteralPath $tree -Recurse -Filter install.env | Select-Object -First 1).FullName
        $lines = @(Get-Content -LiteralPath $envFile | Where-Object { $_ -notmatch '^FORMER_' })
        Set-Content -LiteralPath $envFile -Value ($lines + $formerEnv)
        $script = (Get-ChildItem -LiteralPath $tree -Recurse -Filter install-app.ps1 | Select-Object -First 1).FullName
        $ErrorActionPreference = 'Continue'
        $out = (& powershell.exe -NoProfile -ExecutionPolicy Bypass -File $script install --to $app --files-only 2>&1 |
            ForEach-Object { "$_" }) -join "`n"
        $ok = ($LASTEXITCODE -eq 0)
        $ErrorActionPreference = 'Stop'
        if (-not $ok) { Fail "updating to a rename of the name only failed: $out" }
        if (-not (Test-Path -LiteralPath $cli)) { Fail "a rename of the name only removed the app: $out" }
        if ($out -match 'Replaced|Moving') { Fail "a rename of the name only took the app for a former install: $out" }
        $item = Get-Item -LiteralPath $paths.data -Force -ErrorAction SilentlyContinue
        if (-not $item -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { Fail "a rename of the name only moved the data folder: $out" }
        & $cli version | Out-Null
        if ($LASTEXITCODE -ne 0) { Fail "the app doesn't run after a rename of the name only: $out" }
    }
    # The artifact as it is again, for the uninstall below.
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "installing the artifact again failed: $($r.out)" }

    Write-Output '--- uninstall'
    $ErrorActionPreference = 'Continue'
    $out = & $cli uninstall 2>&1 | Out-String
    $ErrorActionPreference = 'Stop'
    if ($out -notmatch '--yes') { Fail "uninstall without a terminal didn't ask for --yes: $out" }
    & $cli uninstall --purge --yes
    if ($LASTEXITCODE -ne 0) { Fail 'uninstall failed' }
    if (Test-Path -LiteralPath $app) { Fail 'the app is still there' }
    if (Test-Path -LiteralPath $paths.data) { Fail "--purge left $($paths.data)" }
    if ($formerCommand -and (Get-Item -LiteralPath $formerData -Force -ErrorAction SilentlyContinue)) { Fail "--purge left the junction at $formerData" }
    Write-Output 'test-install: OK'
} finally {
    $env:Path = $path
    Remove-Item -LiteralPath $sandbox -Recurse -Force -ErrorAction SilentlyContinue
}
