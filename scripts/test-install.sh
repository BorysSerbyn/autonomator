#!/usr/bin/env bash
set -euo pipefail
relay=""
if [ "${1:-}" = --relay ]; then relay=1; shift; fi
artifact="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
repo="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=scripts/host.sh
. "$repo/scripts/host.sh"
installer="$(cd "$(dirname "${INSTALL_SH:-$repo/install.sh}")" && pwd)/$(basename "${INSTALL_SH:-install.sh}")"
install_var() { sed -n "s/^$1=//p" "$installer" | tr -d '"'; }
name=$(install_var NAME) command=$(install_var COMMAND) folder=$(install_var FOLDER)
[ -n "$name" ] && [ -n "$command" ] && [ -n "$folder" ] || { echo "test-install: $installer doesn't name the app" >&2; exit 1; }
sandbox=$(cd "$(mktemp -d "${TMPDIR:-/tmp}/$command-install-test.XXXXXX")" && pwd -P)
server="" daemon=""
trap '[ -z "$server" ] || kill "$server" 2>/dev/null; [ -z "$daemon" ] || kill "$daemon" 2>/dev/null; rm -rf "$sandbox"' EXIT
export HOME="$sandbox/home & dir" XDG_CONFIG_HOME="$sandbox/home & dir/.config" AUTONO_INSTALL_FILES_ONLY=1
export AUTONO_INSTALL_UNSIGNED=${AUTONO_INSTALL_UNSIGNED-1}
unset INSTALL_DIR BIN_DIR
mkdir -p "$HOME"
fail() { echo "test-install: $*" >&2; exit 1; }
shipped_templates() {
  local n=0 f
  while IFS= read -r f; do
    [ -f "$(dirname "$f")/template.yaml" ] || n=$((n + 1))
  done < <(find "$1" -name '*.prompt' ! -name '_*')
  echo $((n + $(find "$1" -name template.yaml | wc -l | tr -d ' ')))
}

cp "$artifact" "$sandbox/"
(cd "$sandbox" && sha256 "$(basename "$artifact")" > SHA256SUMS)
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
    # shellcheck disable=SC2016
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
  files=$(cd "$HOME" && find . -type f | LC_ALL=C sort | tr '\n' ' ')
  [ "$files" = "./.local/bin/autono-relay ./.local/share/autono-relay/LICENSE.md ./.local/share/autono-relay/examples/Dockerfile ./.local/share/autono-relay/examples/autono-relay.service ./.local/share/autono-relay/examples/compose.yaml " ] ||
    fail "it wrote more than the relay: $files"

  echo "--- update the relay"
  printf '#!/bin/sh\necho 0.0.1\n' > "$bin.tmp" && chmod +x "$bin.tmp" && mv "$bin.tmp" "$bin"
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
    ls "$HOME"/Library/LaunchAgents/*."$command".ui.plist "$HOME"/Library/LaunchAgents/*."$command".daemon.plist >/dev/null ||
      fail "no LaunchAgents"
    plist=$(ls "$HOME"/Library/LaunchAgents/*."$command".daemon.plist)
    plutil -lint -s "$plist" || fail "the daemon's LaunchAgent isn't a valid plist"
    [ "$(plutil -extract ProgramArguments.0 raw -o - "$plist")" = "$app/Contents/MacOS/$command" ] ||
      fail "the daemon's LaunchAgent doesn't run the installed app"
    [ "$(plutil -extract StandardOutPath raw -o - "$plist")" = "$HOME/Library/Logs/$folder/daemon.log" ] ||
      fail "the daemon's LaunchAgent doesn't log to the app's log"
    plutil -lint -s "$HOME"/Library/LaunchAgents/*."$command".ui.plist || fail "the UI's LaunchAgent isn't a valid plist"
    ;;
  Linux)
    app="$HOME/.local/lib/$folder"
    [ -x "$app/bin/$command" ] || fail "no app at $app"
    unit="$XDG_CONFIG_HOME/systemd/user/$command-daemon.service"
    grep -qxF "ExecStart=\"$app/bin/$command\" daemon" "$unit" || fail "the daemon unit doesn't run the installed app"
    grep -qxF "Environment=\"PATH=$HOME/.local/bin:$HOME/.local/bin:/opt/homebrew/bin:/home/linuxbrew/.linuxbrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin\"" "$unit" ||
      fail "the daemon unit's PATH isn't one quoted assignment"
    grep -qxF "Description=$name daemon (runs routines on their schedules and hooks on events)" "$unit" || fail "the daemon unit doesn't name the app"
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

echo "--- the daemon's login item under its old name"
case $(uname -s) in
  Darwin) env_file="$app/Contents/Resources/install.env" retired_dir="$HOME/Library/LaunchAgents" retired_ext=.plist ;;
  *) env_file="$app/share/$folder/install.env" retired_dir="$XDG_CONFIG_HOME/systemd/user" retired_ext="" ;;
esac
retired=$(sed -n 's/^RETIRED_DAEMON_LABEL=//p' "$env_file")
[ -n "$retired" ] || fail "install.env names no retired daemon label"
: > "$retired_dir/$retired$retired_ext"
"$installer" --from "$sandbox/$(basename "$artifact")" --yes --files-only >/dev/null
[ ! -e "$retired_dir/$retired$retired_ext" ] || fail "updating left the daemon's login item under its old name, which would start a second one"

echo "--- the model backend"
backend_in() {
  local run=(env HOME="$1" XDG_CONFIG_HOME="$1/.config" "$1/.local/bin/$command") started
  "${run[@]}" daemon >/dev/null 2>&1 </dev/null &
  started=$!
  for _ in $(seq 50); do "${run[@]}" setup --json >/dev/null 2>&1 && break; sleep 0.2; done
  "${run[@]}" settings get "${2:-llm.backend}" --json
  kill "$started" && wait "$started" 2>/dev/null || true
}
out=$(backend_in "$HOME")
grep -q '"isDefault": *true' <<<"$out" || fail "--yes chose a model backend: $out"
if [ -z "$python" ]; then
  echo "--- choosing the backend: skipped (no python3)"
else
  fresh() {
    local home="$sandbox/fresh-$1" answers=$2
    shift 2
    mkdir -p "$home"
    HOME="$home" XDG_CONFIG_HOME="$home/.config" with_tty "$answers" "$installer" --from "$sandbox/$(basename "$artifact")" --files-only "$@" 2>&1
  }
  picker='\n' offered="Install which?"
  [ "$(shipped_templates "${TEMPLATES:-$repo/templates}")" -gt 0 ] || picker='' offered="No templates to offer"
  out=$(PATH=$system fresh none "9\nnone\n${picker}n\n") || fail "choosing none failed: $out"
  grep -q "Which backend should run your automations" <<<"$out" || fail "a new install with a terminal didn't ask for the backend: $out"
  grep -q "9 isn't one of them" <<<"$out" || fail "a wrong answer wasn't asked again: $out"
  grep -q "$offered" <<<"$out" || fail "a new install with a terminal didn't offer the templates: $out"
  grep -q "Set it up now (sign-ins, trusting what's installed)" <<<"$out" || fail "setup offered the backend again: $out"
  backend_in "$sandbox/fresh-none" llm.needs-provider | grep -q '"value": *false' || fail "choosing none didn't set it: $(backend_in "$sandbox/fresh-none" llm.needs-provider)"
  out=$(PATH=$system fresh none 'n\n') || fail "reinstalling on none failed: $out"
  ! grep -q "Which backend" <<<"$out" || fail "a reinstall asked for the backend again: $out"
  out=$(PATH=$system fresh later "\n${picker}n\n") || fail "choosing later failed: $out"
  backend_in "$sandbox/fresh-later" | grep -q '"isDefault": *true' || fail "Enter chose a backend: $(backend_in "$sandbox/fresh-later")"
  mkdir -p "$sandbox/claude-old"
  printf '#!/bin/sh\necho "0.9.0 (Claude Code)"\n' > "$sandbox/claude-old/claude" && chmod +x "$sandbox/claude-old/claude"
  out=$(PATH="$sandbox/claude-old:$system" fresh claude "1\n${picker}n\n") || fail "choosing claude-code failed: $out"
  grep -q "Claude Code 0.9.0 is too old" <<<"$out" || fail "choosing claude-code didn't check Claude Code: $out"
fi

echo "--- use"
"$cli" version
"$cli" paths
path() { "$cli" paths | sed -n "s/^$1  *//p"; }
case $(path data) in "$HOME"/*) ;; *) fail "paths outside the sandbox home" ;; esac
expect() {
  local what=$1 text=$2 out
  shift 2
  out=$("$@" 2>&1 </dev/null || true)
  case $out in *"$text"*) ;; *) fail "$what: $out" ;; esac
}
"$cli" daemon >/dev/null 2>&1 </dev/null &
daemon=$!
for _ in $(seq 50); do "$cli" setup --json >/dev/null 2>&1 && break; sleep 0.2; done
tmpl=$(path templates)
[ -d "$tmpl" ] || fail "no templates folder at $tmpl"
shipped=$(shipped_templates "$tmpl")
if [ "$shipped" -eq 0 ]; then
  expect "templates list doesn't say none ship" "No templates" "$cli" templates list --all
else
  listed=$("$cli" templates list --all --json | grep -o '"id": *"[^"]*"' | sort -u | wc -l | tr -d ' ')
  [ "$listed" -eq "$shipped" ] || fail "templates list lists $listed of the $shipped templates shipped"
fi
expect "setup --json doesn't offer to choose the backend" '"setting": "llm.backend"' "$cli" setup --json
kill "$daemon" && wait "$daemon" 2>/dev/null || true
daemon=""
expect "login-items doesn't see the installed login items" '"installed": true' "$cli" login-items status --json
if [ "$(uname -s)" = Linux ]; then
  "$cli" login-items status | grep -q "^ui .* starts at login" || fail "login-items doesn't see the tray start at login"
  echo "Hidden=true" >> "$entry"
  "$cli" login-items status | grep -q "^ui .*doesn't start at login" || fail "login-items doesn't see the tray turned off"
  "$installer" --from "$sandbox/$(basename "$artifact")" --yes --files-only >/dev/null
  grep -qx "Hidden=true" "$entry" || fail "reinstalling turned the tray back on at login"
fi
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
"$cli" daemon >/dev/null 2>&1 </dev/null &
daemon=$!
for _ in $(seq 50); do "$cli" setup --json >/dev/null 2>&1 && break; sleep 0.2; done
"$cli" settings set history.retention-days 30 >/dev/null
kill "$daemon" && wait "$daemon" 2>/dev/null || true
daemon=""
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
    base=$(basename "$artifact") v=${base#"$folder"-}
    v=${v%-macos.zip} v=${v%-linux-*.tar.gz}
    mkdir -p "$sandbox/releases/v$v" "$sandbox/fakebin"
    cp "$sandbox/$base" "$sandbox/SHA256SUMS" "$sandbox/releases/v$v/"
    echo "v$v" > "$sandbox/releases/latest"
    start_releases
    printf '#!/bin/sh\necho "$@" >> "%s"\nexit 1\n' "$sandbox/gh-ran" > "$sandbox/fakebin/gh"
    chmod +x "$sandbox/fakebin/gh"
    public() { PATH="$sandbox/fakebin:$PATH" bash "$sandbox/install-public.sh" "$@"; }
    with_token() { GH_TOKEN=test-install-token GITHUB_TOKEN=test-install-token "$@"; }
    unset GH_TOKEN GITHUB_TOKEN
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
