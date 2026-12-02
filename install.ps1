# Installs the app (NAME below) on Windows from its latest release, then
# offers first-run setup (templates, model backend, sign-ins). Experimental:
# Windows 10 1809 or later and 11, amd64 (arm64 Windows runs it emulated);
# unsigned, so Smart App Control, where it's on, blocks it.
#
#   irm https://github.com/<REPO>/releases/latest/download/install.ps1 | iex
#   & ([scriptblock]::Create((irm <that URL>))) --yes        with options
#   .\install.ps1 [options]                                  from a checkout
#
# Options (as install.sh's):
#   --version <vX.Y.Z>   install that release instead of the latest
#   --from <archive>     install a local artifact (verified against a
#                        SHA256SUMS next to it when there is one)
#   --yes                ask nothing; setup is left to `<COMMAND> setup`
#   --files-only         only files: no login items, PATH or Credential
#                        Manager (tests)
#   --without-claude-code
#                        install without Claude Code, for routines on another
#                        model backend (otherwise Claude Code at
#                        CLAUDE_CODE_MIN or later is required, unless only
#                        Codex is installed: then routines run on Codex)
# Environment: INSTALL_DIR (see scripts/install-app.ps1).
#
# It downloads the artifact itself (so no browser marks it as downloaded),
# checks it against the release's SHA256SUMS, unpacks it, clears any mark of
# the web (Unblock-File), and runs the artifact's own installer
# (install-app.ps1), the one `<COMMAND> update` runs.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

# Native <script block>: runs a program, its stderr not an error to stop on
# (Windows PowerShell makes each line of a native command's redirected stderr
# one); what it prints to stdout, as text.
function Native([scriptblock]$run) {
    $ErrorActionPreference = 'Continue'
    return (& $run 2>$null | Out-String)
}

# The app, as install.sh names it (a test keeps the two, and the binary, in step).
$REPO = 'BorysSerbyn/process-automator'
$NAME = 'Process Automator'
$COMMAND = 'procauto'
$FOLDER = 'process-automator'
$PUBLIC = '1'
$CLAUDE_CODE_MIN = '2.1.331'
$WEB = 'https://github.com'

function Say([string]$msg) { [Console]::Error.WriteLine($msg) }
# Die: stops with an error (thrown, not exit: under iex, exit would close my
# PowerShell).
function Die([string]$msg) { throw "install.ps1: $msg" }
function Have([string]$cmd) { [bool](Get-Command $cmd -ErrorAction SilentlyContinue) }

# Version-At-Least <a> <b>: dotted version a is b or later.
function Version-At-Least([string]$a, [string]$b) {
    $x = $a.Split('.'); $y = $b.Split('.')
    for ($i = 0; $i -lt [Math]::Max($x.Count, $y.Count); $i++) {
        $p = 0; $q = 0
        if ($i -lt $x.Count) { $p = [int]$x[$i] }
        if ($i -lt $y.Count) { $q = [int]$y[$i] }
        if ($p -gt $q) { return $true }
        if ($p -lt $q) { return $false }
    }
    return $true
}

# Check-Claude-Code: Claude Code at CLAUDE_CODE_MIN or later; without it,
# Codex (routines then run on it: returns $true).
function Check-Claude-Code {
    $how = 'install it (https://claude.com/claude-code) or Codex (https://developers.openai.com/codex/cli), or pass --without-claude-code to use another model backend'
    if (-not (Have claude) -and (Have codex)) {
        Say 'Claude Code isn''t installed; Codex is: routines will run on Codex (the codex backend, experimental).'
        return $true
    }
    if (-not (Have claude)) { Die "$NAME needs Claude Code $CLAUDE_CODE_MIN or later (or Codex), and neither ``claude`` nor ``codex`` is on your PATH: $how" }
    $out = Native { & claude --version }
    if ($out -notmatch '([0-9]+(\.[0-9]+)+)') { Die "can't tell which Claude Code ``claude`` is (``claude --version`` printed no version): $NAME needs $CLAUDE_CODE_MIN or later" }
    $v = $Matches[1]
    if (-not (Version-At-Least $v $CLAUDE_CODE_MIN)) {
        Die "$NAME needs Claude Code $CLAUDE_CODE_MIN or later, and yours is ${v}: update it (``claude update``), then run this again"
    }
    Say "Claude Code $v OK."
    return $false
}

# Latest-Tag: the tag GitHub's latest-release page redirects to.
function Latest-Tag {
    if (-not $PUBLIC) {
        if (-not (Have gh)) { Die "$REPO's releases are private: install the GitHub CLI (gh) and sign in" }
        return (Native { & gh release view --repo $REPO --json tagName --jq .tagName }).Trim()
    }
    # A renamed repository first redirects to its new name's latest-release
    # page: that's followed (a few times at most).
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

# Download <tag> <file> <dir>: a release file into dir.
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
    $version = ''; $from = ''; $yes = $false; $filesOnly = $false; $claudeCode = $true
    for ($i = 0; $i -lt $argv.Count; $i++) {
        switch ($argv[$i]) {
            '--version' { $i++; $version = $argv[$i] }
            '--from' { $i++; $from = $argv[$i] }
            '--yes' { $yes = $true }
            '--files-only' { $filesOnly = $true }
            '--without-claude-code' { $claudeCode = $false }
            default { Die "unknown option $($argv[$i]) (the script's header lists them)" }
        }
    }
    if (-not [Environment]::Is64BitOperatingSystem) { Die "$NAME needs 64-bit Windows" }
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $useCodex = $false
    if ($claudeCode) { $useCodex = Check-Claude-Code }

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
    # This session's PATH too, so the CLI works here at once.
    if (-not (($env:Path -split ';') -contains $bin)) { $env:Path = "$env:Path;$bin" }
    if ($useCodex) {
        $backend = Native { & $cli settings get llm.backend --json }
        if ($backend -match '"isDefault":\s*true') {
            Native { & $cli settings set llm.backend codex } | Out-Null
            Say "Model backend: codex (sign in with ``codex login`` if you haven't)."
        }
        Native { & $cli mcp connect } | Out-Null
        if ($LASTEXITCODE -eq 0) { Say "Codex has $COMMAND's MCP server: a new Codex session lists its tools." }
        else { Say "Couldn't give Codex $COMMAND's MCP server: ``$COMMAND mcp connect`` says why." }
    }
    if (-not $yes -and [Environment]::UserInteractive -and -not [Console]::IsInputRedirected) {
        $answer = Read-Host 'Set it up now (templates, model backend, sign-ins)? [Y/n]'
        if ($answer -notmatch '^(n|no)$') { & $cli setup; return }
    }
    Say "Next: ``$COMMAND setup`` picks templates, the model backend and sign-ins (``$COMMAND setup --json`` lists the steps)."
}

try {
    Main $args
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    # Run as a file, it fails with a status; under iex, exit would close my
    # PowerShell, so the message is all.
    if ($MyInvocation.MyCommand.Path) { exit 1 }
}
