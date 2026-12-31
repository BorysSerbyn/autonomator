$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

function Native([scriptblock]$run) {
    $ErrorActionPreference = 'Continue'
    return (& $run 2>$null | Out-String)
}

$REPO = 'BorysSerbyn/autonomator'
$NAME = 'Autonomator'
$COMMAND = 'autono'
$FOLDER = 'autonomator'
$PUBLIC = '1'
$WEB = 'https://github.com'

function Say([string]$msg) { [Console]::Error.WriteLine($msg) }
function Die([string]$msg) { throw "install.ps1: $msg" }
function Have([string]$cmd) { [bool](Get-Command $cmd -ErrorAction SilentlyContinue) }

function Provider-Chosen([string]$cli) {
    if ((Native { & $cli providers list --json }) -match '"name":') { return $true }
    return [bool]((Native { & $cli settings get llm.needs-provider --json }) -match '"isDefault":\s*false')
}

function Daemon-Up([string]$cli) {
    Native { & $cli setup --json } | Out-Null
    return $LASTEXITCODE -eq 0
}

function With-Daemon([string]$cli, [scriptblock]$work) {
    $daemon = $null
    if (-not (Daemon-Up $cli)) {
        $daemon = Start-Process -FilePath $cli -ArgumentList 'daemon' -PassThru -WindowStyle Hidden
        for ($i = 0; $i -lt 50 -and -not (Daemon-Up $cli); $i++) { Start-Sleep -Milliseconds 200 }
    }
    try { & $work } finally {
        if ($daemon) { Stop-Process -Id $daemon.Id -Force -ErrorAction SilentlyContinue }
    }
}

function Latest-Tag {
    if (-not $PUBLIC) {
        if (-not (Have gh)) { Die "$REPO's releases are private: install the GitHub CLI (gh) and sign in" }
        return (Native { & gh release view --repo $REPO --json tagName --jq .tagName }).Trim()
    }
    $url = "$WEB/$REPO/releases/latest"
    for ($hops = 0; ; $hops++) {
        $req = [System.Net.HttpWebRequest]::Create($url)
        $req.AllowAutoRedirect = $false
        try { $resp = $req.GetResponse() } catch [System.Net.WebException] {
            if (-not $_.Exception.Response) { Die "can't reach GitHub to find $NAME's latest release" }
            $resp = $_.Exception.Response
        }
        $code = [int]$resp.StatusCode; $location = $resp.Headers['Location']; $resp.Close()
        if ($hops -lt 5 -and $code -ge 300 -and $code -lt 400 -and $location -match '^(https?://[^/]+)?/[^/]+/[^/]+/releases/latest$') {
            $url = [string][System.Uri]::new([System.Uri]$url, $location)
            continue
        }
        break
    }
    if ($code -ge 300 -and $code -lt 400 -and $location -match '/releases/tag/([^/]+)$') { return $Matches[1] }
    if ($code -ge 300 -and $code -lt 400) { return '' }
    if ($code -eq 404) { Die "can't find $NAME's releases: GitHub has no public repository $REPO" }
    Die "can't read $NAME's latest release from GitHub (HTTP $code)"
}

function Download([string]$tag, [string]$file, [string]$dir) {
    if (-not $PUBLIC) {
        & gh release download $tag --repo $REPO --pattern $file --dir $dir
        if ($LASTEXITCODE -ne 0) { Die "release $tag has no $file" }
        return
    }
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$WEB/$REPO/releases/download/$tag/$file" -OutFile (Join-Path $dir $file)
    } catch {
        Die "can't download $file from GitHub (release $tag): $($_.Exception.Message)"
    }
}

function Verify-Sum([string]$file, [string]$sums) {
    $name = Split-Path -Leaf $file
    $want = ''
    foreach ($line in Get-Content -LiteralPath $sums) {
        $parts = $line -split '\s+', 2
        if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $name) { $want = $parts[0].ToLower(); break }
    }
    if (-not $want) { Die "$(Split-Path -Leaf $sums) doesn't list $name" }
    $got = (Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash.ToLower()
    if ($got -ne $want) { Die "${name}: checksum mismatch: not installing it" }
    Say 'Checksum OK.'
}

function Main([string[]]$argv) {
    $version = ''; $from = ''; $yes = $false; $filesOnly = $false
    for ($i = 0; $i -lt $argv.Count; $i++) {
        switch ($argv[$i]) {
            '--version' { $i++; $version = $argv[$i] }
            '--from' { $i++; $from = $argv[$i] }
            '--yes' { $yes = $true }
            '--files-only' { $filesOnly = $true }
            default { Die "unknown option $($argv[$i]) (the script's header lists them)" }
        }
    }
    if (-not [Environment]::Is64BitOperatingSystem) { Die "$NAME needs 64-bit Windows" }
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ("$COMMAND-install-" + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        $sums = ''
        if ($from) {
            if (-not (Test-Path -LiteralPath $from -PathType Leaf)) { Die "no such file: $from" }
            $archive = (Resolve-Path -LiteralPath $from).Path
            $beside = Join-Path (Split-Path -Parent $archive) 'SHA256SUMS'
            if (Test-Path -LiteralPath $beside) { $sums = $beside }
        } else {
            if (-not $version) { $version = Latest-Tag }
            if (-not $version) { Die "$REPO has no releases yet" }
            $v = $version.TrimStart('v')
            $file = "$FOLDER-$v-windows-amd64.zip"
            Say "Downloading $NAME $v ($file)…"
            Download "v$v" $file $tmp
            Download "v$v" 'SHA256SUMS' $tmp
            $archive = Join-Path $tmp $file; $sums = Join-Path $tmp 'SHA256SUMS'
        }
        if ($sums) { Verify-Sum $archive $sums } else { Say "warning: no SHA256SUMS next to ${archive}: its checksum isn't checked" }

        $unpacked = Join-Path $tmp 'unpacked'
        Expand-Archive -LiteralPath $archive -DestinationPath $unpacked
        Get-ChildItem -LiteralPath $unpacked -Recurse -File | Unblock-File
        $installer = Get-ChildItem -LiteralPath $unpacked -Recurse -File -Filter 'install-app.ps1' | Select-Object -First 1
        if (-not $installer) { Die "$archive has no installer (install-app.ps1)" }
        $installArgs = @('install')
        if ($filesOnly) { $installArgs += '--files-only' }
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer.FullName @installArgs
        if ($LASTEXITCODE -ne 0) { Die 'the installer failed' }
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }

    $installDir = if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs' }
    $bin = Join-Path (Join-Path $installDir $FOLDER) 'bin'
    $cli = Join-Path $bin "$COMMAND.exe"
    if (-not (($env:Path -split ';') -contains $bin)) { $env:Path = "$env:Path;$bin" }
    $interactive = -not $yes -and [Environment]::UserInteractive -and -not [Console]::IsInputRedirected
    $next = "Next: ``$COMMAND setup`` sets up a provider to run prompts on, sign-ins and what's installed (``$COMMAND setup --json`` lists what's left)."
    if (-not $interactive) { Say $next; return }
    With-Daemon $cli {
        $steps = "a provider, sign-ins, trusting what's installed"
        if (-not (Provider-Chosen $cli)) {
            & $cli setup --provider
            & $cli pages install
            & $cli templates install
            $steps = "sign-ins, trusting what's installed"
        }
        $answer = Read-Host "Set it up now ($steps)? [Y/n]"
        if ($answer -notmatch '^(n|no)$') { & $cli setup } else { Say $next }
    }
}

try {
    Main $args
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    if ($MyInvocation.MyCommand.Path) { exit 1 }
}
