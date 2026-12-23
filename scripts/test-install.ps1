$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

$artifact = (Resolve-Path -LiteralPath $args[0]).Path
$repo = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$installer = if ($env:INSTALL_PS1) { $env:INSTALL_PS1 } else { Join-Path $repo 'install.ps1' }
$vars = @{}
foreach ($line in Get-Content -LiteralPath $installer) {
    if ($line -match '^\$([A-Z_]+)\s*=\s*''(.*)''\s*$') { $vars[$Matches[1]] = $Matches[2] }
}
$command = $vars.COMMAND; $folder = $vars.FOLDER
if (-not $command -or -not $folder) { throw "test-install: $installer doesn't name the app" }

function Fail([string]$msg) { throw "test-install: $msg" }

$sandbox = Join-Path ([IO.Path]::GetTempPath()) ("$command-install-test-" + [guid]::NewGuid())
$home_ = Join-Path $sandbox 'home & dir'
New-Item -ItemType Directory -Force -Path (Join-Path $home_ 'AppData\Roaming'), (Join-Path $home_ 'AppData\Local') | Out-Null
$env:USERPROFILE = $home_
$env:APPDATA = Join-Path $home_ 'AppData\Roaming'
$env:LOCALAPPDATA = Join-Path $home_ 'AppData\Local'
$env:AUTONO_INSTALL_FILES_ONLY = '1'
Remove-Item Env:\INSTALL_DIR -ErrorAction SilentlyContinue

function Daemon-Up {
    $ErrorActionPreference = 'Continue'
    & $cli setup --json 2>$null | Out-Null
    return $LASTEXITCODE -eq 0
}

function Run-Installer([string[]]$installArgs) {
    $ErrorActionPreference = 'Continue'
    $out = (& powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer @installArgs 2>&1 |
        ForEach-Object { "$_" }) -join "`n"
    return @{ ok = ($LASTEXITCODE -eq 0); out = $out }
}

$path = $env:Path
$daemon = $null
try {
    Copy-Item -LiteralPath $artifact -Destination $sandbox
    $zip = Join-Path $sandbox (Split-Path -Leaf $artifact)
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zip).Hash.ToLower()
    Set-Content -LiteralPath (Join-Path $sandbox 'SHA256SUMS') -Value "$hash  $(Split-Path -Leaf $zip)"

    Write-Output '--- install'
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "install failed: $($r.out)" }
    $app = Join-Path $env:LOCALAPPDATA "Programs\$folder"
    $cli = Join-Path $app "bin\$command.exe"
    if (-not (Test-Path -LiteralPath $cli)) { Fail "no CLI at $cli" }
    $daemon = Start-Process -FilePath $cli -ArgumentList 'daemon' -PassThru -WindowStyle Hidden
    for ($i = 0; $i -lt 50 -and -not (Daemon-Up); $i++) { Start-Sleep -Milliseconds 200 }
    if ($daemon.HasExited) { Fail "the installed daemon didn't keep running (exit $($daemon.ExitCode))" }
    if ((& $cli settings get llm.backend --json | Out-String) -notmatch '"isDefault":\s*true') { Fail "--yes chose a backend: $($r.out)" }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\autonomator-start.exe'))) { Fail 'no autonomator-start beside the CLI (it starts the daemon at login)' }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\autonomator-tray.exe'))) { Fail 'no tray beside the CLI' }
    if (-not (Test-Path -LiteralPath (Join-Path $app 'bin\autonomator-windows.exe'))) { Fail 'no windows app beside the CLI' }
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
    $status = & $cli login-items status --json | Out-String | ConvertFrom-Json
    if ($status.installed) { Fail 'a files-only install wrote login items' }

    Write-Output '--- install over a running copy (an update)'
    $oldNames = 'automator-start.exe', 'automator-tray.exe', 'automator-windows.exe'
    foreach ($old in $oldNames) { Copy-Item -LiteralPath $cli -Destination (Join-Path $app "bin\$old") }
    if ($daemon.HasExited) { Fail "the daemon to update over didn't keep running (exit $($daemon.ExitCode))" }
    & $cli settings set history.retention-days 30 | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'settings set failed with the daemon running' }
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "installing over a running copy failed: $($r.out)" }
    if (-not (Get-ChildItem -LiteralPath (Join-Path $app 'bin') -Filter "$command.exe.old-*")) { Fail 'the running CLI wasn''t put aside' }
    foreach ($old in $oldNames) { if (Test-Path -LiteralPath (Join-Path $app "bin\$old")) { Fail "the update left $old" } }
    & $cli version | Out-Null
    if ($LASTEXITCODE -ne 0) { Fail 'the CLI put in place over a running one doesn''t run' }
    Stop-Process -Id $daemon.Id -Force
    $daemon.WaitForExit()
    $r = Run-Installer @('--from', $zip, '--yes', '--files-only')
    if (-not $r.ok) { Fail "installing again failed: $($r.out)" }
    if (Get-ChildItem -LiteralPath (Join-Path $app 'bin') -Filter '*.old-*') { Fail 'what was put aside wasn''t cleared once it stopped' }
    if (Test-Path -LiteralPath "$app.new") { Fail "an install left $app.new" }

    Write-Output '--- uninstall'
    $ErrorActionPreference = 'Continue'
    $out = & $cli uninstall 2>&1 | Out-String
    $ErrorActionPreference = 'Stop'
    if ($out -notmatch '--yes') { Fail "uninstall without a terminal didn't ask for --yes: $out" }
    & $cli uninstall --purge --yes
    if ($LASTEXITCODE -ne 0) { Fail 'uninstall failed' }
    if (Test-Path -LiteralPath $app) { Fail 'the app is still there' }
    if (Test-Path -LiteralPath $paths.data) { Fail "--purge left $($paths.data)" }
    Write-Output 'test-install: OK'
} finally {
    if ($daemon -and -not $daemon.HasExited) { Stop-Process -Id $daemon.Id -Force; $daemon.WaitForExit() }
    $env:Path = $path
    Remove-Item -LiteralPath $sandbox -Recurse -Force -ErrorAction SilentlyContinue
}
