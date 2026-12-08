#!/usr/bin/env bash
# Installs a release artifact into a throwaway home with install.sh, uses it,
# and uninstalls it with --purge, checking each step. Files only: it never
# starts login items or touches the keychain, so it's safe on a machine with a
# real install (use a BUNDLE_PREFIX of its own when packaging, too).
# Usage: scripts/test-install.sh <artifact>
#        scripts/test-install.sh --relay <relay-artifact>
#   installs the relay with install.sh --relay, updates it, and checks it
#   touched nothing of the app (off Linux, a stand-in uname says Linux, and
#   the Linux binary isn't run).
# INSTALL_SH is the app's installer (default: this repo's install.sh); the
# app's names (NAME, COMMAND, FOLDER) are read from it. When its releases are
# public (PUBLIC=1), it then installs the artifact again as a release served
# by a local stand-in for GitHub's web pages (python3), checking install.sh
# finds and downloads it with curl alone: gh never runs and no token is sent.
set -euo pipefail
relay=""
if [ "${1:-}" = --relay ]; then relay=1; shift; fi
artifact="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
repo="$(cd "$(dirname "$0")/.." && pwd)"
installer="$(cd "$(dirname "${INSTALL_SH:-$repo/install.sh}")" && pwd)/$(basename "${INSTALL_SH:-install.sh}")"
install_var() { sed -n "s/^$1=//p" "$installer" | tr -d '"'; }
name=$(install_var NAME) command=$(install_var COMMAND) folder=$(install_var FOLDER)
[ -n "$name" ] && [ -n "$command" ] && [ -n "$folder" ] || { echo "test-install: $installer doesn't name the app" >&2; exit 1; }
# Resolved (pwd -P), so it matches the paths the app reports: TMPDIR may end
# in a slash, and macOS's /var is /private/var.
sandbox=$(cd "$(mktemp -d "${TMPDIR:-/tmp}/$command-install-test.XXXXXX")" && pwd -P)
server=""
trap '[ -z "$server" ] || kill "$server" 2>/dev/null; rm -rf "$sandbox"' EXIT
# A home with a space and an & in its path, as paths in login items must
# survive (quoting for systemd and desktop entries, XML for plists, and sed).
export HOME="$sandbox/home & dir" XDG_CONFIG_HOME="$sandbox/home & dir/.config" AUTONO_INSTALL_FILES_ONLY=1
# Local builds carry an ad-hoc signature, not the release's Developer ID.
export AUTONO_INSTALL_UNSIGNED=${AUTONO_INSTALL_UNSIGNED-1}
unset INSTALL_DIR BIN_DIR
mkdir -p "$HOME"
fail() { echo "test-install: $*" >&2; exit 1; }
sum() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }

# A SHA256SUMS beside the artifact, as a release has.
cp "$artifact" "$sandbox/"
(cd "$sandbox" && sum "$(basename "$artifact")" > SHA256SUMS)
system=/usr/bin:/bin:/usr/sbin:/sbin
python=$(command -v python3 || true)
with_tty() {
  "$python" -I -c 'import os, pty, select, sys
pid, fd = pty.fork()
if pid == 0:
    os.dup2(os.open(os.devnull, os.O_RDONLY), 0)
    os.execvp(sys.argv[2], sys.argv[2:])
answers = sys.argv[1].split("\\n")[:-1]
out = b""
while True:
    if not select.select([fd], [], [], 1)[0]:
        if answers and out.rstrip().endswith((b":", b"]")):
            os.write(fd, answers.pop(0).encode() + b"\n")
            out += b" "
        continue
    try:
        data = os.read(fd, 4096)
    except OSError:
        break
    if not data:
        break
    out += data
sys.stdout.write(out.decode(errors="replace"))
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))' "$@"
}

# start_releases: a local stand-in for GitHub's web pages serving
# $sandbox/releases (python3), and install-public.sh, the installer reading it.
start_releases() {
  cat > "$sandbox/server.py" <<'EOF'
import http.server, os, re, sys, urllib.parse
root, portfile, log, renamed = sys.argv[1:5]
old, new = renamed.split("=")
class Pages(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = urllib.parse.unquote(urllib.parse.urlsplit(self.path).path)
        with open(log, "a") as f:
            f.write(("AUTH " if self.headers.get("Authorization") else "") + path + "\n")
        if self.headers.get("Authorization"):
            return self.send_error(403)
        # A renamed repository: each of its pages moved to the new name's (301).
        if path.startswith(f"/{old}/"):
            return self.redirect(f"/{new}/" + path[len(old) + 2:], 301)
        m = re.fullmatch(r"/(.+)/releases/latest", path)
        if m:
            latest = os.path.join(root, "latest")
            tag = open(latest).read().strip() if os.path.exists(latest) else ""
            return self.redirect(f"/{m[1]}/releases" + (f"/tag/{tag}" if tag else ""))
        m = re.fullmatch(r"/.+/releases/download/([^/]+)/([^/]+)", path)
        if m and os.path.isfile(os.path.join(root, m[1], m[2])):
            return self.redirect(f"/storage/{m[1]}/{m[2]}")
        m = re.fullmatch(r"/storage/([^/]+)/([^/]+)", path)
        if m and os.path.isfile(os.path.join(root, m[1], m[2])):
            body = open(os.path.join(root, m[1], m[2]), "rb").read()
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            return self.wfile.write(body)
        self.send_error(404)
    def redirect(self, to, code=302):
        self.send_response(code)
        self.send_header("Location", f"http://127.0.0.1:{self.server.server_port}{to}")
        self.end_headers()
    def log_message(self, *args):
        pass
srv = http.server.HTTPServer(("127.0.0.1", 0), Pages)
with open(portfile + ".tmp", "w") as f:
    f.write(str(srv.server_port))
os.rename(portfile + ".tmp", portfile)
srv.serve_forever()
EOF
  python3 -I "$sandbox/server.py" "$sandbox/releases" "$sandbox/port" "$sandbox/requests.log" "renamed/before=$(install_var REPO)" &
  server=$!
  for _ in $(seq 50); do [ -s "$sandbox/port" ] && break; sleep 0.1; done
  [ -s "$sandbox/port" ] || fail "the stand-in for GitHub didn't start"
  sed "s|^WEB=.*|WEB=http://127.0.0.1:$(cat "$sandbox/port")|" "$installer" > "$sandbox/install-public.sh"
}

if [ -n "$relay" ]; then
  base=$(basename "$artifact") arch=${artifact##*-linux-} arch=${arch%.tar.gz}
  v=${base#autono-relay-} v=${v%-linux-*}
  mkdir -p "$sandbox/fakebin" "$sandbox/archive"
  tar -xzf "$artifact" -C "$sandbox/archive"
  if [ "$(uname -s)" != Linux ]; then
    echo "--- the relay is refused off Linux"
    out=$(bash "$installer" --relay --from "$sandbox/$base" 2>&1 </dev/null) && fail "installed the relay on $(uname -s)"
    case $out in *"the relay runs on Linux"*) ;; *) fail "off Linux: $out" ;; esac
    machine=x86_64; [ "$arch" = amd64 ] || machine=aarch64
    # shellcheck disable=SC2016 # $1 is the stand-in's
    printf '#!/bin/sh\ncase "$1" in -m) echo %s ;; *) echo Linux ;; esac\n' "$machine" > "$sandbox/fakebin/uname"
    chmod +x "$sandbox/fakebin/uname"
  fi
  relay_install() { PATH="$sandbox/fakebin:$PATH" bash "${INSTALLER:-$installer}" --relay "$@" 2>&1 </dev/null; }
  bin="$HOME/.local/bin/autono-relay" examples="$HOME/.local/share/autono-relay/examples"
  installed() {
    cmp -s "$bin" "$sandbox/archive/${base%.tar.gz}/bin/autono-relay" || fail "$bin isn't the archive's relay"
    if [ "$(uname -s)" = Linux ]; then [ "$("$bin" version)" = "$v" ] || fail "autono-relay version: $("$bin" version)"; fi
  }

  echo "--- install the relay"
  out=$(relay_install --from "$sandbox/$base") || fail "install.sh --relay: $out"
  echo "$out"
  installed
  for f in Dockerfile compose.yaml autono-relay.service; do [ -f "$examples/$f" ] || fail "no $examples/$f"; done
  case $out in *"Examples to run it (a container, a systemd unit): $examples"*"Next: \`autono-relay setup\`"*) ;; *) fail "it didn't say where the examples are and what's next" ;; esac
  # Nothing of the app: only the relay's files, in a home with nothing else.
  files=$(cd "$HOME" && find . -type f | LC_ALL=C sort | tr '\n' ' ')
  [ "$files" = "./.local/bin/autono-relay ./.local/share/autono-relay/LICENSE.md ./.local/share/autono-relay/examples/Dockerfile ./.local/share/autono-relay/examples/autono-relay.service ./.local/share/autono-relay/examples/compose.yaml " ] ||
    fail "it wrote more than the relay: $files"

  echo "--- update the relay"
  printf '#!/bin/sh\necho 0.0.1\n' > "$bin"
  out=$(relay_install --from "$sandbox/$base") || fail "install.sh --relay again: $out"
  case $out in *"Updated autono-relay from 0.0.1 to $v"*) ;; *) fail "not updated: $out" ;; esac
  installed

  echo "--- a tampered relay is refused"
  cp "$sandbox/SHA256SUMS" "$sandbox/SHA256SUMS.good"
  echo "0000000000000000000000000000000000000000000000000000000000000000  $base" > "$sandbox/SHA256SUMS"
  out=$(relay_install --from "$sandbox/$base") && fail "installed a tampered relay"
  case $out in *"checksum mismatch"*) ;; *) fail "tampered: $out" ;; esac
  mv "$sandbox/SHA256SUMS.good" "$sandbox/SHA256SUMS"

  if [ "$(install_var PUBLIC)" = 1 ] && command -v python3 >/dev/null; then
    echo "--- install the relay from public releases"
    mkdir -p "$sandbox/releases/v$v"
    cp "$sandbox/$base" "$sandbox/SHA256SUMS" "$sandbox/releases/v$v/"
    echo "v$v" > "$sandbox/releases/latest"
    start_releases
    rm "$bin"
    out=$(INSTALLER="$sandbox/install-public.sh" relay_install) || fail "install.sh --relay from the release: $out"
    installed
    grep -q "/releases/download/v$v/$base$" "$sandbox/requests.log" || fail "install.sh didn't download $base"
  fi
  echo "--- ok"
  exit 0
fi

echo "--- install"
"$installer" --from "$sandbox/$(basename "$artifact")" --yes --files-only

cli="$HOME/.local/bin/$command"
[ -L "$cli" ] || fail "no CLI link at $cli"
case $(uname -s) in
  Darwin)
    app="$HOME/Applications/$name.app"
    [ -d "$app" ] || fail "no app at $app"
    codesign --verify --deep --strict "$app" || fail "the installed app's signature doesn't verify"
    ls "$HOME"/Library/LaunchAgents/*."$command".ui.plist "$HOME"/Library/LaunchAgents/*."$command".scheduler.plist >/dev/null ||
      fail "no LaunchAgents"
    plist=$(ls "$HOME"/Library/LaunchAgents/*."$command".scheduler.plist)
    plutil -lint -s "$plist" || fail "the scheduler's LaunchAgent isn't a valid plist"
    [ "$(plutil -extract ProgramArguments.0 raw -o - "$plist")" = "$app/Contents/MacOS/$command" ] ||
      fail "the scheduler's LaunchAgent doesn't run the installed app"
    [ "$(plutil -extract StandardOutPath raw -o - "$plist")" = "$HOME/Library/Logs/$folder/scheduler.log" ] ||
      fail "the scheduler's LaunchAgent doesn't log to the app's log"
    plutil -lint -s "$HOME"/Library/LaunchAgents/*."$command".ui.plist || fail "the UI's LaunchAgent isn't a valid plist"
    ;;
  Linux)
    app="$HOME/.local/lib/$folder"
    [ -x "$app/bin/$command" ] || fail "no app at $app"
    unit="$XDG_CONFIG_HOME/systemd/user/$command-scheduler.service"
    grep -qxF "ExecStart=\"$app/bin/$command\" daemon" "$unit" || fail "the scheduler unit doesn't run the installed app"
    grep -qxF "Environment=\"PATH=$HOME/.local/bin:$HOME/.local/bin:/opt/homebrew/bin:/home/linuxbrew/.linuxbrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin\"" "$unit" ||
      fail "the scheduler unit's PATH isn't one quoted assignment"
    grep -qxF "Description=$name scheduler (runs routines on their schedules)" "$unit" || fail "the scheduler unit doesn't name the app"
    [ -x "$app/bin/autonomator-tray" ] || fail "no tray beside the CLI"
    entry="$XDG_CONFIG_HOME/autostart/$command-tray.desktop"
    grep -qx "Exec=\"$app/bin/autonomator-tray\"" "$entry" || fail "the tray's autostart entry doesn't run the installed tray"
    grep -qx "Name=$name" "$entry" || fail "the tray's autostart entry doesn't name the app"
    menu="$HOME/.local/share/applications/$command.desktop"
    grep -qx "Exec=\"$app/bin/autonomator-tray\" --open" "$menu" || fail "the app menu entry doesn't open the installed tray"
    grep -qx "Name=$name" "$menu" || fail "the app menu entry doesn't name the app"
    grep -qx "Icon=$app/share/$folder/tray/app.png" "$menu" || fail "the app menu entry's icon isn't the app's"
    ;;
esac

echo "--- the model backend"
"$cli" settings get llm.backend --json | grep -q '"isDefault": *true' || fail "--yes chose a model backend"
if [ -z "$python" ]; then
  echo "--- choosing the backend: skipped (no python3)"
else
  fresh() {
    local home="$sandbox/fresh-$1" answers=$2
    shift 2
    mkdir -p "$home"
    HOME="$home" XDG_CONFIG_HOME="$home/.config" with_tty "$answers" "$installer" --from "$sandbox/$(basename "$artifact")" --files-only "$@" 2>&1
  }
  backend_in() { HOME="$sandbox/fresh-$1" XDG_CONFIG_HOME="$sandbox/fresh-$1/.config" "$sandbox/fresh-$1/.local/bin/$command" settings get llm.backend --json; }
  out=$(PATH=$system fresh none '9\nnone\nn\n') || fail "choosing none failed: $out"
  grep -q "Which backend should run your routines" <<<"$out" || fail "a new install with a terminal didn't ask for the backend: $out"
  grep -q "9 isn't one of them" <<<"$out" || fail "a wrong answer wasn't asked again: $out"
  grep -q "Set it up now (templates, sign-ins)" <<<"$out" || fail "setup offered the backend again: $out"
  backend_in none | grep -q '"value": *"none"' || fail "choosing none didn't set it: $(backend_in none)"
  out=$(PATH=$system fresh none 'n\n') || fail "reinstalling on none failed: $out"
  ! grep -q "Which backend" <<<"$out" || fail "a reinstall asked for the backend again: $out"
  out=$(PATH=$system fresh later '\nn\n') || fail "choosing later failed: $out"
  backend_in later | grep -q '"isDefault": *true' || fail "Enter chose a backend: $(backend_in later)"
  mkdir -p "$sandbox/claude-old"
  printf '#!/bin/sh\necho "0.9.0 (Claude Code)"\n' > "$sandbox/claude-old/claude" && chmod +x "$sandbox/claude-old/claude"
  out=$(PATH="$sandbox/claude-old:$system" fresh claude '1\nn\n') || fail "choosing claude-code failed: $out"
  grep -q "Claude Code 0.9.0 is too old" <<<"$out" || fail "choosing claude-code didn't check Claude Code: $out"
fi

echo "--- use"
"$cli" version
"$cli" paths
# path <name>: one of `paths`' (its text, not JSON, which escapes & as \u0026).
path() { "$cli" paths | sed -n "s/^$1  *//p"; }
case $(path data) in "$HOME"/*) ;; *) fail "paths outside the sandbox home" ;; esac
expect() { # expect <what> <text> <command>...: the command's output contains text
  local what=$1 text=$2 out
  shift 2
  out=$("$@" 2>&1 </dev/null || true)
  case $out in *"$text"*) ;; *) fail "$what: $out" ;; esac
}
# The templates the artifact ships list (or, when it ships none, it says so).
tmpl=$(path templates)
[ -d "$tmpl" ] || fail "no templates folder at $tmpl"
# A routine template is a .prompt file outside a template folder; a folder
# with a template.yaml (a program, hook or watcher) is one template.
shipped=0
while IFS= read -r f; do
  [ -f "$(dirname "$f")/template.yaml" ] || shipped=$((shipped + 1))
done < <(find "$tmpl" -name '*.prompt' ! -name '_*')
shipped=$((shipped + $(find "$tmpl" -name template.yaml | wc -l | tr -d ' ')))
if [ "$shipped" -eq 0 ]; then
  expect "templates list doesn't say none ship" "No templates" "$cli" templates list --all
else
  # Each template once, by ID: a hook's watcher is listed under the hook.
  listed=$("$cli" templates list --all --json | grep -o '"id": *"[^"]*"' | sort -u | wc -l | tr -d ' ')
  [ "$listed" -eq "$shipped" ] || fail "templates list lists $listed of the $shipped templates shipped"
fi
expect "setup --json lists no backend step" '"step": "backend"' "$cli" setup --json
expect "login-items doesn't see the installed login items" '"installed": true' "$cli" login-items status --json
if [ "$(uname -s)" = Linux ]; then
  # The tray turned off at login (its entry hidden, as `login-items disable`
  # does; not run here, as it would turn off the real scheduler) stays off
  # through a reinstall.
  "$cli" login-items status | grep -q "^ui .* starts at login" || fail "login-items doesn't see the tray start at login"
  echo "Hidden=true" >> "$entry"
  "$cli" login-items status | grep -q "^ui .*doesn't start at login" || fail "login-items doesn't see the tray turned off"
  "$installer" --from "$sandbox/$(basename "$artifact")" --yes --files-only >/dev/null
  grep -qx "Hidden=true" "$entry" || fail "reinstalling turned the tray back on at login"
fi
# Without --yes and with no terminal at all (no controlling one: piped from
# curl over ssh, an agent's shell), it installs, asks nothing, and succeeds.
# no_tty runs a command in a new session, so /dev/tty can't be opened (macOS
# has no setsid command).
no_tty() {
  python3 -c 'import os, sys
pid = os.fork()
if pid == 0:
    os.setsid()
    os.execvp(sys.argv[1], sys.argv[1:])
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))' "$@"
}
out=$(no_tty "$installer" --from "$sandbox/$(basename "$artifact")" --files-only 2>&1 </dev/null) ||
  fail "installing without a terminal failed: $out"
case $out in *"$command setup"*) ;; *) fail "installing without a terminal didn't point to setup: $out" ;; esac
# A copy that fails halfway (a full disk) leaves the installed app as it
# was, and says so.
mkdir -p "$sandbox/failbin"
for tool in cp ditto; do
  real=$(command -v "$tool" || true)
  [ -n "$real" ] || continue
  printf '#!/bin/sh\ncase "$*" in *.new) echo "%s: no space left on device" >&2; exit 1 ;; esac\nexec %s "$@"\n' "$tool" "$real" > "$sandbox/failbin/$tool"
  chmod +x "$sandbox/failbin/$tool"
done
if out=$(PATH="$sandbox/failbin:$PATH" "$installer" --from "$sandbox/$(basename "$artifact")" --yes --files-only 2>&1); then
  fail "a failed copy installed: $out"
fi
case $out in *"left as it was"*) ;; *) fail "a failed copy didn't say the app was left as it was: $out" ;; esac
"$cli" version >/dev/null || fail "a failed copy broke the installed app"
[ ! -e "$app.new" ] && [ ! -e "$app.old" ] || fail "a failed copy left $app.new or $app.old"
expect "uninstall without a terminal didn't ask for --yes" "--yes" "$cli" uninstall
"$cli" settings set history.retention-days 30 >/dev/null
data=$(path data)
[ -d "$data" ] || fail "no data folder at $data"

echo "--- uninstall"
"$cli" uninstall --purge --yes
[ ! -e "$app" ] || fail "the app is still there"
[ ! -L "$cli" ] || fail "the CLI link is still there"
[ ! -e "$data" ] || fail "--purge left $data"
leftover=$(find "$HOME" \( -name "*$command*" -o -name "$folder" \) -print)
[ -z "$leftover" ] || fail "left behind: $leftover"

if [ "$(install_var PUBLIC)" = 1 ]; then
  if ! command -v python3 >/dev/null; then
    echo "--- public releases: skipped (no python3)"
  else
    echo "--- install from public releases"
    # A release as GitHub's web pages serve it: /<repo>/releases/latest
    # redirects to the latest tag's page, /<repo>/releases/download/<tag>/<file>
    # to where the file is stored. Requests carrying a token are refused and
    # logged.
    base=$(basename "$artifact") v=${base#"$folder"-}
    v=${v%-macos.zip} v=${v%-linux-*.tar.gz}
    mkdir -p "$sandbox/releases/v$v" "$sandbox/fakebin"
    cp "$sandbox/$base" "$sandbox/SHA256SUMS" "$sandbox/releases/v$v/"
    echo "v$v" > "$sandbox/releases/latest"
    start_releases
    # No gh (one first on PATH records being run): with no token set, a private
    # installer would ask it for one; with one set, the token must not be sent.
    printf '#!/bin/sh\necho "$@" >> "%s"\nexit 1\n' "$sandbox/gh-ran" > "$sandbox/fakebin/gh"
    chmod +x "$sandbox/fakebin/gh"
    public() { PATH="$sandbox/fakebin:$PATH" bash "$sandbox/install-public.sh" "$@"; }
    with_token() { GH_TOKEN=test-install-token GITHUB_TOKEN=test-install-token "$@"; }
    unset GH_TOKEN GITHUB_TOKEN
    # refused <what> <text> <install.sh args>...: install.sh fails, saying text and nothing about signing in.
    refused() {
      local what=$1 text=$2 out
      shift 2
      if out=$(public "$@" --yes --files-only 2>&1 </dev/null); then fail "$what: installed"; fi
      case $out in *"$text"*) ;; *) fail "$what: $out" ;; esac
      ! grep -Eiq '(^|[^a-z])gh([^a-z]|$)|token|github sign[- ]?in|signed in to github|gh auth' <<<"$out" || fail "$what mentions signing in: $out"
    }

    with_token public --yes --files-only </dev/null
    [ -L "$cli" ] || fail "no CLI link at $cli after installing the latest public release"
    "$cli" version
    public --version "v$v" --yes --files-only </dev/null
    "$cli" uninstall --purge --yes
    grep -qx "/[^ ]*/releases/latest" "$sandbox/requests.log" || fail "install.sh didn't ask for the latest release"
    # From a renamed repository (GitHub redirects its pages).
    sed "s|^REPO=.*|REPO=renamed/before|" "$sandbox/install-public.sh" > "$sandbox/install-renamed.sh"
    PATH="$sandbox/fakebin:$PATH" bash "$sandbox/install-renamed.sh" --yes --files-only </dev/null ||
      fail "install.sh didn't install the latest release from a renamed repository"
    "$cli" version >/dev/null
    "$cli" uninstall --purge --yes
    grep -qx "/renamed/before/releases/latest" "$sandbox/requests.log" || fail "install.sh didn't ask the renamed repository"
    grep -q "/releases/download/v$v/$base$" "$sandbox/requests.log" || fail "install.sh didn't download $base"

    refused "a release without this machine's download" "release v0.0.1 has no" --version v0.0.1
    echo "0000000000000000000000000000000000000000000000000000000000000000  $base" > "$sandbox/releases/v$v/SHA256SUMS"
    refused "a tampered download" "checksum mismatch"
    rm "$sandbox/releases/latest"
    refused "no releases" "has no releases yet"

    [ ! -e "$sandbox/gh-ran" ] || fail "gh was run: $(cat "$sandbox/gh-ran")"
    ! grep -q '^AUTH ' "$sandbox/requests.log" || fail "a token was sent: $(grep '^AUTH ' "$sandbox/requests.log")"
  fi
fi
echo "--- ok"
