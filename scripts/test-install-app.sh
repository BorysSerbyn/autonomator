#!/usr/bin/env bash
# Tests install-app.sh's functions under its own `set -euo pipefail`, against
# fake OS tools that behave like the real ones, so it runs anywhere and never
# touches launchd, the Keychain or a keyring:
#   - LaunchAgents (stop_agent, load_agent, disabled): `launchctl print` of an
#     agent that isn't loaded exits 113. An update stops the agents, then
#     (re)loads each one: stopping one that isn't loaded mustn't end the script.
#   - purge_secrets on both OSes: a locked store is reported, not "removed".
#   - The Linux app menu entry: written with the tray's path quoted (a home
#     with a space, & and $), and removed.
#   - A server (--server, Linux): its kind in the installed install.env, no
#     tray, windows app, autostart or menu entry; kept by an update given
#     --server; a desktop installed over it brings them back; refused on macOS.
#   - An update over automator-* frontends stops them and leaves none.
set -euo pipefail
repo="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "test-launch-agents: $*" >&2; exit 1; }

mkdir -p "$tmp/bin" "$tmp/state"
# The fake keeps one file per loaded agent; bootstrap takes the label from the
# plist's file name, as ours are named <label>.plist.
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

# Each case in its own bash, with install-app.sh's functions and shell options.
run() {
  bash -c '. "$1"; shift; "$@"' _ "$repo/scripts/install-app.sh" "$@"
}
loaded() { [ -f "$tmp/state/$1" ]; }

# Stopping an agent that isn't loaded: fine, twice in a row.
run stop_agent dev.test.ui || fail "stop_agent of an agent that isn't loaded failed"
run stop_agent dev.test.ui || fail "stop_agent failed the second time"

# An update: the agents are stopped, then loaded (each stopped again first).
: > "$tmp/state/dev.test.scheduler"
run stop_agent dev.test.scheduler || fail "stop_agent of a loaded agent failed"
loaded dev.test.scheduler && fail "stop_agent left the agent loaded"
run load_agent "$tmp/dev.test.scheduler.plist" dev.test.scheduler || fail "load_agent after a stop failed"
loaded dev.test.scheduler || fail "load_agent didn't load the agent"

# Reloading an agent that's loaded: stopped, then loaded again.
run load_agent "$tmp/dev.test.scheduler.plist" dev.test.scheduler || fail "load_agent of a loaded agent failed"
loaded dev.test.scheduler || fail "the reloaded agent isn't loaded"

# disabled reads the list whatever grep does.
run disabled off.agent || fail "disabled missed a disabled agent"
if run disabled dev.test.scheduler; then fail "disabled reported an enabled agent"; fi

# purge_secrets: fake security and secret-tool keep a count of the service's
# items, and refuse to change anything while "locked".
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
purge() { # purge <os> <items> <locked:yes|no>: purge_secrets' output, items left after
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

# The app menu entry, files only, for an app under a home with a space, & and $.
menu_home="$tmp/home & \$dir"
mkdir -p "$menu_home/app/bin" "$menu_home/app/share/acme/tray"
printf '#!/bin/sh\n' > "$menu_home/app/bin/autonomator-tray"
chmod +x "$menu_home/app/bin/autonomator-tray"
cp "$repo/scripts/app.desktop.in" "$tmp/"
menu() { # menu <function> [args]: with the installer's names, in that home
  HOME="$menu_home" XDG_DATA_HOME="" OS=linux NAME="Acme Auto" COMMAND=acme FOLDER=acme here="$tmp" \
    AUTONO_INSTALL_FILES_ONLY=1 files_only=1 bash -c '. "$1"; shift; "$@"' _ "$repo/scripts/install-app.sh" "$@"
}
menu install_menu_entry "$menu_home/app" >/dev/null || fail "install_menu_entry failed"
entry="$menu_home/.local/share/applications/acme.desktop"
grep -qxF "Exec=\"$tmp/home & \\\\\$dir/app/bin/autonomator-tray\" --open" "$entry" ||
  fail "the app menu entry's Exec isn't the tray, quoted, with --open: $(grep Exec "$entry")"
grep -qxF "Name=Acme Auto" "$entry" || fail "the app menu entry doesn't name the app"
grep -qxF "Icon=$menu_home/app/share/acme/tray/app.png" "$entry" || fail "the app menu entry's icon: $(grep Icon "$entry")"
grep -qxF "Categories=Utility;" "$entry" || fail "the app menu entry has no category"
menu remove_menu_entry || fail "remove_menu_entry failed"
[ ! -e "$entry" ] || fail "remove_menu_entry left the entry"
menu remove_menu_entry || fail "remove_menu_entry of no entry failed"

# A fake user manager, and fake apps, for the server cases.
cat > "$tmp/bin/systemctl" <<'EOF2'
#!/usr/bin/env bash
# A user manager whose units are files in $FAKE_SYSTEMD: <unit>.enabled, <unit>.running.
[ "$1" = --user ] && shift
echo "$*" >> "$FAKE_SYSTEMD/calls"
case $1 in
  show-environment) echo "HOME=$HOME" ;;
  is-enabled) [ "$2" = --quiet ] && shift; [ -f "$FAKE_SYSTEMD/$2.enabled" ] ;;
  enable) : > "$FAKE_SYSTEMD/$2.enabled" ;;
  disable) rm -f "$FAKE_SYSTEMD/$2.enabled" ;;
  start|restart) : > "$FAKE_SYSTEMD/$2.running" ;;
  stop) rm -f "$FAKE_SYSTEMD/$2.running" ;;
  daemon-reload) ;;
  *) exit 0 ;;
esac
EOF2
chmod +x "$tmp/bin/systemctl"
# app <os> <dir>: a fake Acme app tree.
app() {
  local os=$1 dir=$2 res bin ui sched exes
  if [ "$os" = macos ]; then
    res="$dir/Contents/Resources" bin="$dir/Contents/MacOS" ui=dev.acme.ui sched=dev.acme.scheduler exes="acme AutonomatorUI"
  else
    res="$dir/share/acme" bin="$dir/bin" ui=acme-tray.desktop sched=acme-scheduler.service
    exes="acme autonomator-tray autonomator-windows"
  fi
  mkdir -p "$res/tray" "$bin"
  for e in $exes; do printf '#!/bin/sh\n' > "$bin/$e" && chmod +x "$bin/$e"; done
  cp "$repo/scripts/install-app.sh" "$repo/scripts/"*.in "$res/"
  printf 'OS=%s\nNAME="Acme"\nCOMMAND=acme\nFOLDER=acme\nVERSION=9\nBUNDLE_ID=dev.acme\nUI_LABEL=%s\nSCHED_LABEL=%s\nKEYCHAIN_SERVICE=dev.acme\n' \
    "$os" "$ui" "$sched" > "$res/install.env"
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
out=$(inst install --server) || fail "server: installing a server over a desktop failed: $out"
[ "$(kind)" = server ] || fail "server: the kind recorded is $(kind)"
[ ! -e "$dest/bin/autonomator-tray" ] && [ ! -e "$dest/bin/autonomator-windows" ] || fail "server: the tray or the windows app is installed"
[ ! -e "$h/.config/autostart/acme-tray.desktop" ] && [ ! -e "$h/.local/share/applications/acme.desktop" ] ||
  fail "server: the tray's autostart or app menu entry is left"
[ -f "$tmp/state/acme-scheduler.service.running" ] || fail "server: the scheduler isn't running"
out=$(inst install --to "$dest" --server) || fail "server: the update failed: $out"
[ "$(kind)" = server ] && [ "$(grep -c '^INSTALL_KIND=' "$dest/share/acme/install.env")" = 1 ] || fail "server: the update didn't keep the kind once"
out=$(inst install) || fail "server: installing a desktop over a server failed: $out"
[ "$(kind)" = desktop ] && [ -x "$dest/bin/autonomator-tray" ] && [ -f "$h/.config/autostart/acme-tray.desktop" ] ||
  fail "server: a desktop over a server: $(kind): $out"
printf '#!/bin/sh\n' | tee "$dest/bin/automator-tray" > "$dest/bin/automator-windows"
out=$(inst install) || fail "old names: the update failed: $out"
[ ! -e "$dest/bin/automator-tray" ] && [ ! -e "$dest/bin/automator-windows" ] || fail "old names: the update left the automator-* binaries"
grep -qx "Exec=\"$dest/bin/autonomator-tray\"" "$h/.config/autostart/acme-tray.desktop" || fail "old names: the autostart entry doesn't run autonomator-tray"
for os in macos linux; do
  out=$(OS=$os files_only='' UI_LABEL=ui SCHED_LABEL=sched bash -c '. "$1"; stop_agent() { :; }; systemctl() { :; }; stop_copies() { echo "$1"; }; stop_tray() { echo "$1"; }; close_windows() { echo "$1"; }; stop_items /app' _ "$repo/scripts/install-app.sh")
  case $out in *AutomatorUI* | *automator-tray*automator-windows*) ;; *) fail "old names: $os's update doesn't stop them: $out" ;; esac
done
app macos "$tmp/server/mac.app"
out=$(HOME="$h" bash "$tmp/server/mac.app/Contents/Resources/install-app.sh" install --server 2>&1) && fail "server: --server installed on macOS: $out"
case $out in *"Linux only"*) ;; *) fail "server: macOS refused --server without saying why: $out" ;; esac

echo "--- ok"
