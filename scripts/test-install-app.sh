#!/usr/bin/env bash
set -euo pipefail
repo="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "test-launch-agents: $*" >&2; exit 1; }

mkdir -p "$tmp/bin" "$tmp/state"
cat > "$tmp/bin/launchctl" <<'EOF'
#!/usr/bin/env bash
state=$FAKE_LAUNCHD
echo "$*" >> "$state/calls"
case $1 in
  print)
    label=${2##*/}
    [ -f "$state/$label" ] || { echo "Could not find service \"$label\"" >&2; exit 113; }
    printf '%s = {\n\tstate = running\n\tpid = 99999999\n}\n' "$2" ;;
  print-disabled)
    printf 'disabled services = {\n\t"off.agent" => disabled\n'
    [ ! -f "$state/disabled" ] || sed 's/.*/\t"&" => disabled/' "$state/disabled"
    printf '}\n' ;;
  bootout)
    label=${2##*/}
    [ -f "$state/$label" ] || { echo "Boot-out failed: 3: No such process" >&2; exit 3; }
    rm -f "$state/$label" ;;
  bootstrap)
    label=$(basename "$3" .plist)
    [ ! -f "$state/$label" ] || { echo "Bootstrap failed: 5: Input/output error" >&2; exit 5; }
    : > "$state/$label" ;;
  enable) [ ! -f "$state/disabled" ] || { grep -vxF "${2##*/}" "$state/disabled" > "$state/disabled.new" || true; mv "$state/disabled.new" "$state/disabled"; } ;;
  disable) echo "${2##*/}" >> "$state/disabled" ;;
  *) echo "fake launchctl: unexpected $*" >&2; exit 64 ;;
esac
EOF
chmod +x "$tmp/bin/launchctl"
export PATH="$tmp/bin:$PATH" FAKE_LAUNCHD="$tmp/state"

run() {
  bash -c '. "$1"; shift; "$@"' _ "$repo/scripts/install-app.sh" "$@"
}
loaded() { [ -f "$tmp/state/$1" ]; }

run stop_agent dev.test.ui || fail "stop_agent of an agent that isn't loaded failed"
run stop_agent dev.test.ui || fail "stop_agent failed the second time"

: > "$tmp/state/dev.test.daemon"
run stop_agent dev.test.daemon || fail "stop_agent of a loaded agent failed"
loaded dev.test.daemon && fail "stop_agent left the agent loaded"
run load_agent "$tmp/dev.test.daemon.plist" dev.test.daemon || fail "load_agent after a stop failed"
loaded dev.test.daemon || fail "load_agent didn't load the agent"

run load_agent "$tmp/dev.test.daemon.plist" dev.test.daemon || fail "load_agent of a loaded agent failed"
loaded dev.test.daemon || fail "the reloaded agent isn't loaded"

run disabled off.agent || fail "disabled missed a disabled agent"
if run disabled dev.test.daemon; then fail "disabled reported an enabled agent"; fi

cat > "$tmp/bin/security" <<'EOF2'
#!/usr/bin/env bash
n=$(cat "$FAKE_STORE/items")
case $1 in
  delete-generic-password)
    [ ! -f "$FAKE_STORE/locked" ] || exit 51
    [ "$n" -gt 0 ] || exit 44
    echo $((n - 1)) > "$FAKE_STORE/items" ;;
  find-generic-password) [ "$n" -gt 0 ] || exit 44 ;;
  *) exit 64 ;;
esac
EOF2
cat > "$tmp/bin/secret-tool" <<'EOF2'
#!/usr/bin/env bash
n=$(cat "$FAKE_STORE/items")
case $1 in
  clear) [ ! -f "$FAKE_STORE/locked" ] || exit 1; echo 0 > "$FAKE_STORE/items" ;;
  search) [ "$n" -eq 0 ] || printf '[/org/freedesktop/secrets/collection/login/1]\nlabel = x\n' ;;
  *) exit 64 ;;
esac
EOF2
chmod +x "$tmp/bin/security" "$tmp/bin/secret-tool"
export FAKE_STORE="$tmp/store"
mkdir -p "$FAKE_STORE"
purge() {
  echo "$2" > "$FAKE_STORE/items"
  rm -f "$FAKE_STORE/locked"
  [ "$3" = no ] || : > "$FAKE_STORE/locked"
  OS=$1 KEYCHAIN_SERVICE=dev.test run purge_secrets 2>&1 || fail "purge_secrets failed on $1"
  echo "left=$(cat "$FAKE_STORE/items")"
}
for os in macos linux; do
  out=$(purge "$os" 3 no)
  case $out in *"Removed the app's secrets (dev.test)"*left=0) ;; *) fail "$os: purge didn't remove the secrets: $out" ;; esac
  out=$(purge "$os" 0 no)
  case $out in *"Removed the app's secrets"*left=0) ;; *) fail "$os: purge with nothing stored: $out" ;; esac
  out=$(purge "$os" 2 yes)
  case $out in *"couldn't be removed"*"locked"*left=2) ;; *) fail "$os: a locked store wasn't reported: $out" ;; esac
done

menu_home="$tmp/home & \$dir"
mkdir -p "$menu_home/app/bin" "$menu_home/app/share/acme/tray"
printf '#!/bin/sh\n' > "$menu_home/app/bin/autonomator-tray"
chmod +x "$menu_home/app/bin/autonomator-tray"
cp "$repo/scripts/app.desktop.in" "$repo/scripts/windows.desktop.in" "$tmp/"
menu() {
  HOME="$menu_home" XDG_DATA_HOME="" OS=linux NAME="Acme Auto" COMMAND=acme FOLDER=acme BUNDLE_ID=dev.acme here="$tmp" \
    AUTONO_INSTALL_FILES_ONLY=1 files_only=1 bash -c '. "$1"; shift; "$@"' _ "$repo/scripts/install-app.sh" "$@"
}
menu install_menu_entry "$menu_home/app" >/dev/null || fail "install_menu_entry failed"
entry="$menu_home/.local/share/applications/acme.desktop"
grep -qxF "Exec=\"$tmp/home & \\\\\$dir/app/bin/autonomator-tray\" --open" "$entry" ||
  fail "the app menu entry's Exec isn't the tray, quoted, with --open: $(grep Exec "$entry")"
grep -qxF "Name=Acme Auto" "$entry" || fail "the app menu entry doesn't name the app"
grep -qxF "Icon=$menu_home/app/share/acme/tray/app.png" "$entry" || fail "the app menu entry's icon: $(grep Icon "$entry")"
grep -qxF "Categories=Utility;" "$entry" || fail "the app menu entry has no category"
windows="$menu_home/.local/share/applications/dev.acme.windows.desktop"
if ! grep -qxF "Icon=$menu_home/app/share/acme/tray/app.png" "$windows" || ! grep -qxF "NoDisplay=true" "$windows" ||
  ! grep -qxF "StartupWMClass=dev.acme.windows" "$windows"; then
  fail "no hidden entry named for the windows' app id, with the app's icon (Wayland shows its icon from it): $(cat "$windows" 2>&1)"
fi
menu remove_menu_entry || fail "remove_menu_entry failed"
[ ! -e "$entry" ] && [ ! -e "$windows" ] || fail "remove_menu_entry left an entry"
menu remove_menu_entry || fail "remove_menu_entry of no entry failed"

cat > "$tmp/bin/systemctl" <<'EOF2'
#!/usr/bin/env bash
[ "$1" = --user ] && shift
if [ -f "$FAKE_SYSTEMD/no-session" ] || { [ -f "$FAKE_SYSTEMD/session-at" ] && [ "${XDG_RUNTIME_DIR:-}" != "$(cat "$FAKE_SYSTEMD/session-at")" ]; }; then
  echo "Failed to connect to user scope bus via local transport" >&2
  exit 1
fi
echo "$*" >> "$FAKE_SYSTEMD/calls"
verb=$1 now=""
shift
[ "${1:-}" != --quiet ] || shift
[ "${1:-}" != --now ] || { now=1; shift; }
for unit in "$@"; do
  case $verb in
    is-enabled) [ -f "$FAKE_SYSTEMD/$unit.enabled" ] || exit 1 ;;
    enable) : > "$FAKE_SYSTEMD/$unit.enabled" ;;
    disable) rm -f "$FAKE_SYSTEMD/$unit.enabled"; [ -z "$now" ] || rm -f "$FAKE_SYSTEMD/$unit.running" ;;
    start|restart) : > "$FAKE_SYSTEMD/$unit.running" ;;
    stop) rm -f "$FAKE_SYSTEMD/$unit.running" ;;
  esac
done
[ "$verb" != show-environment ] || echo "HOME=$HOME"
EOF2
chmod +x "$tmp/bin/systemctl"
app() {
  local os=$1 dir=$2 res bin ui daemon retired exes
  if [ "$os" = macos ]; then
    res="$dir/Contents/Resources" bin="$dir/Contents/MacOS" ui=dev.acme.ui daemon=dev.acme.daemon retired=dev.acme.scheduler
    exes="acme AutonomatorUI"
  else
    res="$dir/share/acme" bin="$dir/bin" ui=acme-tray.desktop daemon=acme-daemon.service retired=acme-scheduler.service
    exes="acme autonomator-tray autonomator-windows"
  fi
  mkdir -p "$res/tray" "$bin"
  for e in $exes; do printf '#!/bin/sh\n' > "$bin/$e" && chmod +x "$bin/$e"; done
  cat >> "$bin/acme" <<'EOF2'
echo "$*" >> "$FAKE_SYSTEMD/core-calls"
EOF2
  cp "$repo/scripts/install-app.sh" "$repo/scripts/"*.in "$res/"
  printf 'OS=%s\nNAME="Acme"\nCOMMAND=acme\nFOLDER=acme\nVERSION=9\nBUNDLE_ID=dev.acme\nUI_LABEL=%s\nDAEMON_LABEL=%s\nRETIRED_DAEMON_LABEL=%s\nKEYCHAIN_SERVICE=dev.acme\n' \
    "$os" "$ui" "$daemon" "$retired" > "$res/install.env"
}
h="$tmp/server/home dir"
rm -rf "$tmp/server" "$tmp/state"
mkdir -p "$h" "$tmp/state"
export FAKE_SYSTEMD="$tmp/state"
release="$tmp/server/release/x" dest="$h/.local/lib/acme"
app linux "$release"
installer="$release/share/acme/install-app.sh"
inst() { HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$installer" "$@" 2>&1; }
kind() { sed -n 's/^INSTALL_KIND=//p' "$dest/share/acme/install.env"; }
out=$(inst install) || fail "server: the desktop install failed: $out"
[ "$(kind)" = desktop ] && [ -f "$h/.config/autostart/acme-tray.desktop" ] || fail "server: the desktop install: $(kind): $out"
[ ! -e "$tmp/state/core-calls" ] || fail "a first install was recorded as an update: $(cat "$tmp/state/core-calls")"
sed -i.was 's/^VERSION=.*/VERSION=8/' "$dest/share/acme/install.env"
out=$(inst install) || fail "an update: $out"
[ "$(cat "$tmp/state/core-calls")" = "update installed 8" ] || fail "an update nobody watched wasn't recorded over the version before: $(cat "$tmp/state/core-calls")"
rm "$tmp/state/core-calls"
out=$(inst install --files-only) || fail "--files-only: $out"
[ ! -e "$tmp/state/core-calls" ] || fail "--files-only touched the app's data"
out=$(inst install --server) || fail "server: installing a server over a desktop failed: $out"
[ "$(kind)" = server ] || fail "server: the kind recorded is $(kind)"
[ ! -e "$dest/bin/autonomator-tray" ] && [ ! -e "$dest/bin/autonomator-windows" ] || fail "server: the tray or the windows app is installed"
[ ! -e "$h/.config/autostart/acme-tray.desktop" ] && [ ! -e "$h/.local/share/applications/acme.desktop" ] ||
  fail "server: the tray's autostart or app menu entry is left"
[ -f "$tmp/state/acme-daemon.service.running" ] || fail "server: the daemon isn't running"
out=$(inst install --to "$dest" --server) || fail "server: the update failed: $out"
[ "$(kind)" = server ] && [ "$(grep -c '^INSTALL_KIND=' "$dest/share/acme/install.env")" = 1 ] || fail "server: the update didn't keep the kind once"
out=$(inst install) || fail "server: installing a desktop over a server failed: $out"
[ "$(kind)" = desktop ] && [ -x "$dest/bin/autonomator-tray" ] && [ -f "$h/.config/autostart/acme-tray.desktop" ] ||
  fail "server: a desktop over a server: $(kind): $out"
printf '#!/bin/sh\n' | tee "$dest/bin/automator-tray" > "$dest/bin/automator-windows"
out=$(inst install) || fail "old names: the update failed: $out"
[ ! -e "$dest/bin/automator-tray" ] && [ ! -e "$dest/bin/automator-windows" ] || fail "old names: the update left the automator-* binaries"
grep -qx "Exec=\"$dest/bin/autonomator-tray\"" "$h/.config/autostart/acme-tray.desktop" || fail "old names: the autostart entry doesn't run autonomator-tray"
units="$h/.config/systemd/user"
for was in enabled disabled; do
  rm -f "$tmp/state/acme-daemon.service.enabled" "$units/acme-daemon.service"
  : > "$units/acme-scheduler.service" && : > "$tmp/state/acme-scheduler.service.running"
  if [ $was = enabled ]; then : > "$tmp/state/acme-scheduler.service.enabled"; fi
  out=$(inst install) || fail "old daemon unit ($was): the update failed: $out"
  [ ! -e "$units/acme-scheduler.service" ] && [ ! -e "$tmp/state/acme-scheduler.service.running" ] &&
    [ ! -e "$tmp/state/acme-scheduler.service.enabled" ] || fail "old daemon unit ($was): the update left it, which would start a second daemon"
  [ -f "$tmp/state/acme-daemon.service.running" ] || fail "old daemon unit ($was): the daemon isn't running"
  case $was in
    enabled) [ -f "$tmp/state/acme-daemon.service.enabled" ] || fail "old daemon unit: the daemon no longer starts at login" ;;
    disabled) [ ! -f "$tmp/state/acme-daemon.service.enabled" ] || fail "old daemon unit: a daemon turned off at login was turned on" ;;
  esac
done
bare() { env -u XDG_RUNTIME_DIR -u DBUS_SESSION_BUS_ADDRESS HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$installer" "$@" 2>&1; }
retired_running() {
  rm -f "$tmp/state/acme-daemon.service.enabled" "$tmp/state/acme-daemon.service.running" "$units/acme-daemon.service"
  : > "$units/acme-scheduler.service" && : > "$tmp/state/acme-scheduler.service.running" && : > "$tmp/state/acme-scheduler.service.enabled"
}
retired_running
echo "/run/user/$(id -u)" > "$tmp/state/session-at"
out=$(bare install --server) || fail "a plain ssh command: the update failed: $out"
[ ! -e "$units/acme-scheduler.service" ] && [ ! -e "$tmp/state/acme-scheduler.service.running" ] &&
  [ -f "$tmp/state/acme-daemon.service.running" ] && [ -f "$tmp/state/acme-daemon.service.enabled" ] ||
  fail "a plain ssh command: the update didn't find the user session that runs the daemon: $out"
retired_running
: > "$tmp/state/no-session" && : > "$dest/kept"
if out=$(bare install --server); then fail "no user session: the update said it worked: $out"; fi
case $out in *"nothing is changed"*) ;; *) fail "no user session: the update didn't say why it changed nothing: $out" ;; esac
[ -f "$units/acme-scheduler.service" ] && [ -f "$tmp/state/acme-scheduler.service.running" ] && [ -e "$dest/kept" ] ||
  fail "no user session: the update changed what was installed, and a running daemon may have none to restart it: $out"
rm -f "$units/acme-scheduler.service" "$dest/kept"
out=$(bare install --server) || fail "no user session and no daemon unit: the update refused, though there's no daemon to keep running: $out"
[ ! -e "$dest/kept" ] || fail "no user session and no daemon unit: the files weren't updated: $out"
case $out in *"No systemd user session here"*) ;; *) fail "no user session and no daemon unit: no note that the daemon isn't started: $out" ;; esac
rm -f "$tmp/state/no-session" "$tmp/state/session-at"
agents="$h/Library/LaunchAgents"
mkdir -p "$agents"
: > "$agents/dev.acme.scheduler.plist" && : > "$tmp/state/dev.acme.scheduler" && echo dev.acme.scheduler >> "$tmp/state/disabled"
HOME="$h" OS=macos files_only="" DAEMON_LABEL=dev.acme.daemon RETIRED_DAEMON_LABEL=dev.acme.scheduler FOLDER=acme run retire_daemon ||
  fail "old LaunchAgent: retire_daemon failed"
if [ -e "$agents/dev.acme.scheduler.plist" ] || loaded dev.acme.scheduler; then
  fail "old LaunchAgent: it's left, which would start a second daemon"
fi
grep -qx dev.acme.daemon "$tmp/state/disabled" || fail "old LaunchAgent: a daemon turned off at login was turned on"
for os in macos linux; do
  out=$(OS=$os files_only='' UI_LABEL=ui DAEMON_LABEL=daemon bash -c '. "$1"; stop_agent() { :; }; systemctl() { :; }; stop_copies() { echo "$1"; }; stop_tray() { echo "$1"; }; close_windows() { echo "$1"; }; stop_items /app' _ "$repo/scripts/install-app.sh")
  case $out in *AutomatorUI* | *automator-tray*automator-windows*) ;; *) fail "old names: $os's update doesn't stop them: $out" ;; esac
done
app macos "$tmp/server/mac.app"
out=$(HOME="$h" bash "$tmp/server/mac.app/Contents/Resources/install-app.sh" install --server 2>&1) && fail "server: --server installed on macOS: $out"
case $out in *"Linux only"*) ;; *) fail "server: macOS refused --server without saying why: $out" ;; esac
cat > "$tmp/bin/ditto" <<'EOF2'
#!/bin/sh
cp -R "$1" "$2"
EOF2
chmod +x "$tmp/bin/ditto"
out=$(HOME="$h" bash "$tmp/server/mac.app/Contents/Resources/install-app.sh" install --to "$tmp/server/Mac.app" 2>&1) ||
  fail "no GUI session: the macOS install failed, though no login item can be running: $out"
case $out in *"No GUI session here"*) ;; *) fail "no GUI session: macOS didn't say its login items start at the next login: $out" ;; esac
[ -x "$tmp/server/Mac.app/Contents/MacOS/acme" ] && [ -f "$agents/dev.acme.daemon.plist" ] || fail "no GUI session: the app or its login items weren't put in place: $out"

echo "--- ok"
