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
#   - Replacing an install made under the app's former names (macOS, with
#     the fake launchctl; Linux, with a fake systemctl): from the former
#     version's update (--to its app) and from a new install beside it; its
#     login items, app, CLI link and menu entry replaced, `migrate` run,
#     starting at login kept as it was; again, nothing left to do.
#   - A rename of the name only (its command, folder and identifiers kept;
#     the former.env giving only FORMER_NAME, or the others the same as the
#     app's): on macOS the app moves to its new name, its login items and CLI
#     link following it, and `migrate` is run for the status line; on Linux
#     the tree stays where it is. Nothing of the app's own is removed or moved
#     onto itself, the app updated from is never taken for the former one,
#     and an install a release without this already updated in place (the
#     new name in the former app) moves too.
#   - A server (--server, Linux): its kind in the installed install.env, no
#     tray, windows app, autostart or menu entry; kept by an update given
#     --server; a desktop installed over it brings them back; refused on macOS.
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
printf '#!/bin/sh\n' > "$menu_home/app/bin/automator-tray"
chmod +x "$menu_home/app/bin/automator-tray"
cp "$repo/scripts/app.desktop.in" "$tmp/"
menu() { # menu <function> [args]: with the installer's names, in that home
  HOME="$menu_home" XDG_DATA_HOME="" OS=linux NAME="Acme Auto" COMMAND=acme FOLDER=acme here="$tmp" \
    AUTONO_INSTALL_FILES_ONLY=1 files_only=1 bash -c '. "$1"; shift; "$@"' _ "$repo/scripts/install-app.sh" "$@"
}
menu install_menu_entry "$menu_home/app" >/dev/null || fail "install_menu_entry failed"
entry="$menu_home/.local/share/applications/acme.desktop"
grep -qxF "Exec=\"$tmp/home & \\\\\$dir/app/bin/automator-tray\" --open" "$entry" ||
  fail "the app menu entry's Exec isn't the tray, quoted, with --open: $(grep Exec "$entry")"
grep -qxF "Name=Acme Auto" "$entry" || fail "the app menu entry doesn't name the app"
grep -qxF "Icon=$menu_home/app/share/acme/tray/app.png" "$entry" || fail "the app menu entry's icon: $(grep Icon "$entry")"
grep -qxF "Categories=Utility;" "$entry" || fail "the app menu entry has no category"
menu remove_menu_entry || fail "remove_menu_entry failed"
[ ! -e "$entry" ] || fail "remove_menu_entry left the entry"
menu remove_menu_entry || fail "remove_menu_entry of no entry failed"

# Replacing an install made under the former names. A fake app of each
# version: its CLI records what it's run with (the new one's `migrate`).
cat > "$tmp/bin/ditto" <<'EOF2'
#!/bin/sh
exec cp -R "$1" "$2"
EOF2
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
chmod +x "$tmp/bin/ditto" "$tmp/bin/systemctl"
# app <os> <dir> <name> <command> <folder> <former names...>: a fake app tree.
app() {
  local os=$1 dir=$2 name=$3 command=$4 folder=$5 res core
  if [ "$os" = macos ]; then res="$dir/Contents/Resources" core="$dir/Contents/MacOS/$command"
  else res="$dir/share/$folder" core="$dir/bin/$command"; fi
  mkdir -p "$res" "$(dirname "$core")"
  printf '#!/bin/sh\necho "%s $*" >> "%s/ran"\n' "$command" "$tmp" > "$core"
  chmod +x "$core"
  cp "$repo/scripts/install-app.sh" "$repo/scripts/"*.in "$res/"
  if [ "$os" = macos ]; then
    printf '#!/bin/sh\n' > "$dir/Contents/MacOS/AutomatorUI"
    printf 'OS=macos\nNAME="%s"\nCOMMAND=%s\nFOLDER=%s\nVERSION=9\nBUNDLE_ID=dev.%s\nUI_LABEL=dev.%s.ui\nSCHED_LABEL=dev.%s.scheduler\nKEYCHAIN_SERVICE=dev.%s\n' \
      "$name" "$command" "$folder" "$command" "$command" "$command" "$command" > "$res/install.env"
  else
    mkdir -p "$dir/share/$folder/tray"
    printf '#!/bin/sh\n' > "$dir/bin/automator-tray"
    chmod +x "$dir/bin/automator-tray"
    printf 'OS=linux\nNAME="%s"\nCOMMAND=%s\nFOLDER=%s\nVERSION=9\nBUNDLE_ID=dev.%s\nUI_LABEL=%s-tray.desktop\nSCHED_LABEL=%s-scheduler.service\nKEYCHAIN_SERVICE=dev.%s\n' \
      "$name" "$command" "$folder" "$command" "$command" "$command" "$command" > "$res/install.env"
  fi
  if [ $# -gt 5 ] && [ -z "$7" ]; then
    printf 'FORMER_NAME="%s"\nFORMER_COMMAND=\nFORMER_FOLDER=\nFORMER_BUNDLE_ID=\nFORMER_KEYCHAIN_SERVICE=\nFORMER_UI_LABEL=\nFORMER_SCHED_LABEL=\n' \
      "$6" >> "$res/install.env"
  elif [ $# -gt 5 ]; then
    local fname=$6 fcommand=$7 ffolder=$8
    printf 'FORMER_NAME="%s"\nFORMER_COMMAND=%s\nFORMER_FOLDER=%s\nFORMER_BUNDLE_ID=dev.%s\nFORMER_KEYCHAIN_SERVICE=dev.%s\n' \
      "$fname" "$fcommand" "$ffolder" "$fcommand" "$fcommand" >> "$res/install.env"
    if [ "$os" = macos ]; then
      printf 'FORMER_UI_LABEL=dev.%s.ui\nFORMER_SCHED_LABEL=dev.%s.scheduler\n' "$fcommand" "$fcommand" >> "$res/install.env"
    else
      printf 'FORMER_UI_LABEL=%s-tray.desktop\nFORMER_SCHED_LABEL=%s-scheduler.service\n' "$fcommand" "$fcommand" >> "$res/install.env"
    fi
  fi
}
for os in macos linux; do
  h="$tmp/former-$os/home dir"
  rm -rf "$tmp/former-$os" "$tmp/state" "$tmp/ran"
  mkdir -p "$h" "$tmp/state"
  export FAKE_SYSTEMD="$tmp/state"
  if [ "$os" = macos ]; then
    former="$h/Applications/Old Auto.app" new="$h/Applications/New Auto.app"
    core=Contents/MacOS fcore="$former/Contents/MacOS/oldauto" res="Contents/Resources"
    data="$h/Library/Application Support/old-auto"
  else
    former="$h/.local/lib/old-auto" new="$h/.local/lib/new-auto"
    core=bin fcore="$former/bin/oldauto" res="share/new-auto"
    data="$h/.config/old-auto"
  fi
  app "$os" "$former" "Old Auto" oldauto old-auto
  app "$os" "$tmp/former-$os/release/x" "New Auto" newauto new-auto "Old Auto" oldauto old-auto
  release="$tmp/former-$os/release/x"
  mkdir -p "$data" "$h/.local/bin"
  ln -s "$fcore" "$h/.local/bin/oldauto"
  # The former version installed, with its login items running, the UI turned
  # off at login; a former link of someone else's elsewhere is left alone.
  HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$former" -name install-app.sh)" login-items >/dev/null ||
    fail "$os: installing the former version's login items failed"
  if [ "$os" = macos ]; then
    { loaded dev.oldauto.scheduler && loaded dev.oldauto.ui; } || fail "macos: the former login items aren't loaded"
    echo dev.oldauto.ui > "$tmp/state/disabled"
    mkdir -p "$h/Library/Logs/old-auto" && echo log > "$h/Library/Logs/old-auto/scheduler.log"
  else
    [ -f "$tmp/state/oldauto-scheduler.service.running" ] || fail "linux: the former scheduler isn't running"
    rm "$tmp/state/oldauto-scheduler.service.enabled" # turned off at login
    echo "Hidden=true" >> "$h/.config/autostart/oldauto-tray.desktop"
    [ -f "$h/.local/share/applications/oldauto.desktop" ] || fail "linux: no former app menu entry"
  fi
  # The former version's update runs the new installer with --to its app.
  out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install --to "$former" 2>&1) ||
    fail "$os: the update from the former version failed: $out"
  [ -x "$new/$core/newauto" ] || fail "$os: the new app isn't at $new: $out"
  [ ! -e "$former" ] || fail "$os: the former app is still there"
  [ "$(readlink "$h/.local/bin/newauto")" = "$new/$core/newauto" ] || fail "$os: no CLI link to the new app"
  [ ! -e "$h/.local/bin/oldauto" ] && [ ! -L "$h/.local/bin/oldauto" ] || fail "$os: the former CLI link is still there"
  grep -qxF "newauto migrate --former-app $former" "$tmp/ran" || fail "$os: migrate wasn't run: $(cat "$tmp/ran" 2>/dev/null)"
  if [ "$os" = macos ]; then
    for f in "$h/Library/LaunchAgents/"*oldauto*; do [ ! -e "$f" ] || fail "macos: a former LaunchAgent is still there: $f"; done
    if loaded dev.oldauto.scheduler || loaded dev.oldauto.ui; then fail "macos: a former login item is still loaded"; fi
    { loaded dev.newauto.scheduler && loaded dev.newauto.ui; } || fail "macos: the new login items aren't loaded"
    grep -qx dev.newauto.ui "$tmp/state/disabled" || fail "macos: the UI, off at login, is on at login now"
    grep -qx dev.newauto.scheduler "$tmp/state/disabled" && fail "macos: the scheduler is off at login now"
    [ "$(cat "$h/Library/Logs/new-auto/scheduler.log")" = log ] && [ ! -e "$h/Library/Logs/old-auto" ] || fail "macos: the logs weren't moved"
  else
    [ ! -e "$h/.config/systemd/user/oldauto-scheduler.service" ] || fail "linux: the former unit is still there"
    [ ! -e "$h/.config/autostart/oldauto-tray.desktop" ] || fail "linux: the former autostart entry is still there"
    [ ! -e "$h/.local/share/applications/oldauto.desktop" ] || fail "linux: the former app menu entry is still there"
    [ -f "$tmp/state/newauto-scheduler.service.running" ] || fail "linux: the new scheduler isn't running"
    [ ! -f "$tmp/state/newauto-scheduler.service.enabled" ] || fail "linux: the scheduler, off at login, is on at login now"
    grep -qx "Hidden=true" "$h/.config/autostart/newauto-tray.desktop" || fail "linux: the tray, off at login, is on at login now"
    [ -f "$h/.local/share/applications/newauto.desktop" ] || fail "linux: no app menu entry"
  fi
  # What migrate does to the data folder (the fake app's doesn't): moved, a link left.
  mv "$data" "${data%old-auto}new-auto" && ln -s "${data%old-auto}new-auto" "$data"
  # Again (an update of the new version): nothing of the former is left to do.
  rm -f "$tmp/ran"
  out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install --to "$new" 2>&1) ||
    fail "$os: updating again failed: $out"
  case $out in *"Old Auto"*) fail "$os: updating again replaced the former install again: $out" ;; esac
  # The data folder left as a folder (the move failed, or the former app was
  # removed by hand): a new install beside it runs migrate.
  rm "$data" && mkdir "$data"
  out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install 2>&1) ||
    fail "$os: installing with the former data left failed: $out"
  grep -qx "newauto migrate" "$tmp/ran" || fail "$os: migrate wasn't run for the former data left"
  # A fresh install beside a former one (install.sh, not the former update).
  rm -rf "$new" "$tmp/ran"
  app "$os" "$former" "Old Auto" oldauto old-auto
  out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install 2>&1) ||
    fail "$os: installing beside the former version failed: $out"
  [ -x "$new/$core/newauto" ] && [ ! -e "$former" ] || fail "$os: installing beside the former version didn't replace it: $out"
done

# A rename of the name only: Chrono Automator to Chrono Auto, chrono-auto kept.
for os in macos linux; do
  for kept in "" chrono-auto; do
    case="$os, FORMER_NAME only"
    [ -z "$kept" ] || case="$os, the other former names the app's own"
    h="$tmp/name-$os/home dir"
    rm -rf "$tmp/name-$os" "$tmp/state" "$tmp/ran"
    mkdir -p "$h/.local/bin" "$tmp/state"
    export FAKE_SYSTEMD="$tmp/state"
    if [ "$os" = macos ]; then
      former="$h/Applications/Chrono Automator.app" new="$h/Applications/Chrono Auto.app"
      core=Contents/MacOS data="$h/Library/Application Support/chrono-auto"
    else
      former="$h/.local/lib/chrono-auto" new="$h/.local/lib/chrono-auto"
      core=bin data="$h/.config/chrono-auto"
    fi
    release="$tmp/name-$os/release/x"
    app "$os" "$release" "Chrono Auto" chrono-auto chrono-auto "Chrono Automator" "$kept" "$kept"
    for from in before in-place; do
      rm -rf "$former" "$new" "$tmp/ran" "$data" "$h/Library"
      # The version updated from: before the rename, or one a release without
      # this updated in place (the new name in the former app, no former names).
      if [ $from = before ]; then app "$os" "$former" "Chrono Automator" chrono-auto chrono-auto
      else app "$os" "$former" "Chrono Auto" chrono-auto chrono-auto; fi
      mkdir -p "$data" && echo kept > "$data/config.yaml"
      ln -sfn "$former/$core/chrono-auto" "$h/.local/bin/chrono-auto"
      HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$former" -name install-app.sh)" login-items >/dev/null ||
        fail "$case, $from: installing the former version's login items failed"
      if [ "$os" = macos ]; then
        echo dev.chrono-auto.ui > "$tmp/state/disabled"
        mkdir -p "$h/Library/Logs/chrono-auto" && echo log > "$h/Library/Logs/chrono-auto/scheduler.log"
      else
        echo "Hidden=true" >> "$h/.config/autostart/chrono-auto-tray.desktop"
      fi
      # The former version's update: the new installer, --to its app.
      out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install --to "$former" 2>&1) ||
        fail "$case, $from: the update failed: $out"
      [ -x "$new/$core/chrono-auto" ] || fail "$case, $from: the app isn't at $new: $out"
      grep -qxF 'NAME="Chrono Auto"' "$(find "$new" -name install.env)" || fail "$case, $from: $new isn't the new version"
      [ "$(readlink "$h/.local/bin/chrono-auto")" = "$new/$core/chrono-auto" ] || fail "$case, $from: the CLI link: $(readlink "$h/.local/bin/chrono-auto")"
      [ "$(cat "$data/config.yaml")" = kept ] && [ ! -L "$data" ] || fail "$case, $from: the data folder was moved"
      if [ "$os" = macos ]; then
        [ ! -e "$former" ] || fail "$case, $from: the former app is still there: $out"
        grep -qxF "chrono-auto migrate --former-app $former" "$tmp/ran" || fail "$case, $from: migrate wasn't run: $(cat "$tmp/ran" 2>/dev/null)"
        for label in dev.chrono-auto.ui dev.chrono-auto.scheduler; do
          grep -qF "$new/" "$h/Library/LaunchAgents/$label.plist" || fail "$case, $from: $label doesn't run the app at $new"
          loaded $label || fail "$case, $from: $label isn't loaded"
        done
        grep -qx dev.chrono-auto.ui "$tmp/state/disabled" || fail "$case, $from: the UI, off at login, is on at login now"
        grep -qx dev.chrono-auto.scheduler "$tmp/state/disabled" && fail "$case, $from: the scheduler is off at login now"
        [ "$(cat "$h/Library/Logs/chrono-auto/scheduler.log")" = log ] || fail "$case, $from: the logs were moved"
      else
        [ ! -e "$tmp/ran" ] || fail "$case, $from: migrate was run with nothing to move: $(cat "$tmp/ran")"
        case $out in *Replaced*|*Moving*) fail "$case, $from: the tree was taken for a former install: $out" ;; esac
        [ -f "$h/.config/systemd/user/chrono-auto-scheduler.service" ] && [ -f "$tmp/state/chrono-auto-scheduler.service.running" ] ||
          fail "$case, $from: the scheduler's unit or run is gone"
        grep -qx "Hidden=true" "$h/.config/autostart/chrono-auto-tray.desktop" || fail "$case, $from: the tray's autostart entry: off at login is lost, or it's gone"
        [ -f "$h/.local/share/applications/chrono-auto.desktop" ] || fail "$case, $from: no app menu entry"
      fi
      # Again (an update of the new version): nothing of the former is left to do.
      rm -f "$tmp/ran"
      out=$(HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$(find "$release" -name install-app.sh)" install --to "$new" 2>&1) ||
        fail "$case, $from: updating again failed: $out"
      [ -x "$new/$core/chrono-auto" ] || fail "$case, $from: updating again removed the app: $out"
      [ ! -e "$tmp/ran" ] || fail "$case, $from: updating again ran migrate: $(cat "$tmp/ran")"
      case $out in *Replaced*) fail "$case, $from: updating again replaced a former install: $out" ;; esac
    done
    # A fresh install (install.sh) beside the former app: it's replaced.
    if [ "$os" = macos ]; then
      rm -rf "$new"
      app "$os" "$former" "Chrono Automator" chrono-auto chrono-auto
      ln -sfn "$former/$core/chrono-auto" "$h/.local/bin/chrono-auto"
      out=$(HOME="$h" bash "$(find "$release" -name install-app.sh)" install 2>&1) ||
        fail "$case: installing beside the former version failed: $out"
      [ -x "$new/$core/chrono-auto" ] && [ ! -e "$former" ] || fail "$case: installing beside the former version didn't replace it: $out"
      [ "$(readlink "$h/.local/bin/chrono-auto")" = "$new/$core/chrono-auto" ] || fail "$case: the CLI link after a fresh install"
      # login-items (Homebrew's) with the CLI link still at the former app:
      # it's replaced, the link following it.
      app "$os" "$former" "Chrono Automator" chrono-auto chrono-auto
      ln -sfn "$former/$core/chrono-auto" "$h/.local/bin/chrono-auto"
      rm -rf "$new" && cp -R "$release" "$new"
      out=$(HOME="$h" bash "$new/Contents/Resources/install-app.sh" login-items 2>&1) || fail "$case: login-items failed: $out"
      [ ! -e "$former" ] && [ "$(readlink "$h/.local/bin/chrono-auto")" = "$new/$core/chrono-auto" ] ||
        fail "$case: login-items left the former app or the link: $out"
    fi
  done
done

h="$tmp/server/home dir"
rm -rf "$tmp/server" "$tmp/state"
mkdir -p "$h" "$tmp/state"
export FAKE_SYSTEMD="$tmp/state"
release="$tmp/server/release/x" dest="$h/.local/lib/acme"
app linux "$release" Acme acme acme
printf '#!/bin/sh\n' > "$release/bin/automator-windows"
installer="$release/share/acme/install-app.sh"
inst() { HOME="$h" XDG_CONFIG_HOME="" XDG_DATA_HOME="" bash "$installer" "$@" 2>&1; }
kind() { sed -n 's/^INSTALL_KIND=//p' "$dest/share/acme/install.env"; }
out=$(inst install) || fail "server: the desktop install failed: $out"
[ "$(kind)" = desktop ] && [ -f "$h/.config/autostart/acme-tray.desktop" ] || fail "server: the desktop install: $(kind): $out"
out=$(inst install --server) || fail "server: installing a server over a desktop failed: $out"
[ "$(kind)" = server ] || fail "server: the kind recorded is $(kind)"
[ ! -e "$dest/bin/automator-tray" ] && [ ! -e "$dest/bin/automator-windows" ] || fail "server: the tray or the windows app is installed"
[ ! -e "$h/.config/autostart/acme-tray.desktop" ] && [ ! -e "$h/.local/share/applications/acme.desktop" ] ||
  fail "server: the tray's autostart or app menu entry is left"
[ -f "$tmp/state/acme-scheduler.service.running" ] || fail "server: the scheduler isn't running"
out=$(inst install --to "$dest" --server) || fail "server: the update failed: $out"
[ "$(kind)" = server ] && [ "$(grep -c '^INSTALL_KIND=' "$dest/share/acme/install.env")" = 1 ] || fail "server: the update didn't keep the kind once"
out=$(inst install) || fail "server: installing a desktop over a server failed: $out"
[ "$(kind)" = desktop ] && [ -x "$dest/bin/automator-tray" ] && [ -f "$h/.config/autostart/acme-tray.desktop" ] ||
  fail "server: a desktop over a server: $(kind): $out"
app macos "$tmp/server/mac.app" Acme acme acme
out=$(HOME="$h" bash "$tmp/server/mac.app/Contents/Resources/install-app.sh" install --server 2>&1) && fail "server: --server installed on macOS: $out"
case $out in *"Linux only"*) ;; *) fail "server: macOS refused --server without saying why: $out" ;; esac

echo "--- ok"
