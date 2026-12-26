#!/usr/bin/env bash
set -euo pipefail

main() {
  here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
  root=$(cd "$here/../.." && pwd)
  unset INSTALL_KIND
  # shellcheck source=/dev/null
  . "$here/install.env"

  local action=${1:-}
  [ $# -gt 0 ] && shift
  to="" purge="" config="" files_only=${AUTONO_INSTALL_FILES_ONLY:-}
  INSTALL_KIND=${INSTALL_KIND:-desktop}
  while [ $# -gt 0 ]; do
    case $1 in
      --to) to=$2; shift 2 ;;
      --purge) purge=1; shift ;;
      --config) config=$2; shift 2 ;;
      --files-only) files_only=1; shift ;;
      --server) INSTALL_KIND=server; shift ;;
      *) die "unknown option $1" ;;
    esac
  done

  [ "$INSTALL_KIND" != server ] || [ "$OS" = linux ] || die "a server is installed on Linux only"
  BIN_DIR=${BIN_DIR:-$HOME/.local/bin}
  if [ "$OS" = macos ]; then
    INSTALL_DIR=${INSTALL_DIR:-$HOME/Applications}
    app_name="$NAME.app" core_rel="Contents/MacOS/$COMMAND"
  else
    INSTALL_DIR=${INSTALL_DIR:-$HOME/.local/lib}
    app_name="$FOLDER" core_rel="bin/$COMMAND"
  fi

  case $action in install | login-items) [ "$OS" = macos ] || ! system || user_session || no_daemon_to_keep ;; esac
  case $action in
    install) install_app ;;
    login-items) login_items "$root" ;;
    uninstall) uninstall_app ;;
    *) die "usage: install-app.sh install [--to <path>] [--server] | login-items | uninstall [--purge] [--config <file>]" ;;
  esac
}

die() { echo "install-app.sh: $*" >&2; exit 1; }
system() { [ -z "$files_only" ]; }

install_app() {
  local dest link=1 replaced
  if [ -n "$to" ]; then
    dest=$to link=""
  else
    dest="$INSTALL_DIR/$app_name"
  fi
  mkdir -p "$(dirname "$dest")"
  replaced=$(version_at "$dest")
  if [ "$root" != "$dest" ]; then
    stop_items "$dest"
    rm -rf "$dest.new" "$dest.old"
    if ! copy_app "$root" "$dest.new" || ! swap_in "$dest"; then
      rm -rf "$dest.new"
      if [ -x "$dest/$core_rel" ]; then login_items "$dest" >/dev/null || true; fi
      die "couldn't put $NAME $VERSION in place at $dest: the app there is left as it was"
    fi
    rm -rf "$dest.old"
  fi
  record_kind "$dest"
  if [ -n "$link" ]; then
    mkdir -p "$BIN_DIR"
    ln -sfn "$dest/$core_rel" "$BIN_DIR/$COMMAND"
  fi
  record_update "$dest" "$replaced"
  login_items "$dest"
  echo "Installed $NAME $VERSION ($INSTALL_KIND): $dest"
  if [ -n "$link" ]; then echo "CLI: $BIN_DIR/$COMMAND"; fi
}

version_at() { sed -n 's/^VERSION=//p' "$1/${here#"$root"/}/install.env" 2>/dev/null || true; }

watched() { [ -t 1 ]; }

record_update() {
  system && ! watched && [ -n "$2" ] || return 0
  "$1/$core_rel" update installed "$2" || echo "The update couldn't be recorded, so the app won't say it was updated." >&2
}

record_kind() {
  [ "$OS" = linux ] || return 0
  local env="$1/${here#"$root"/}/install.env"
  grep -v '^INSTALL_KIND=' "$env" > "$env.new" || true
  echo "INSTALL_KIND=$INSTALL_KIND" >> "$env.new"
  mv "$env.new" "$env"
  [ "$INSTALL_KIND" = server ] || return 0
  if system; then
    stop_tray "$1/bin/autonomator-tray"
    close_windows "$1/bin/autonomator-windows"
  fi
  rm -f "$1/bin/autonomator-tray" "$1/bin/autonomator-windows"
}

copy_app() {
  if [ "$OS" = macos ]; then ditto "$1" "$2"; else cp -R "$1" "$2"; fi
}

swap_in() {
  local dest=$1
  if [ -e "$dest" ]; then mv "$dest" "$dest.old" || return 1; fi
  mv "$dest.new" "$dest" && return 0
  if [ -e "$dest.old" ]; then mv "$dest.old" "$dest"; fi
  return 1
}

daemon_path() {
  echo "$BIN_DIR:$HOME/.local/bin:/opt/homebrew/bin:/home/linuxbrew/.linuxbrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
}

login_items() {
  local app=$1
  if [ "$OS" = macos ]; then
    local agents="$HOME/Library/LaunchAgents" logs="$HOME/Library/Logs/$FOLDER"
    mkdir -p "$agents" "$logs"
    sed -e "s|__LABEL__|$(plist_value "$UI_LABEL")|" \
      -e "s|__PROGRAM__|$(plist_value "$app/Contents/MacOS/AutonomatorUI")|" \
      "$here/launchagent.plist.in" > "$agents/$UI_LABEL.plist"
    sed -e "s|__LABEL__|$(plist_value "$DAEMON_LABEL")|" -e "s|__PROGRAM__|$(plist_value "$app/$core_rel")|" \
      -e "s|__PATH__|$(plist_value "$(daemon_path)")|" -e "s|__LOG__|$(plist_value "$logs/daemon.log")|" \
      "$here/daemon.plist.in" > "$agents/$DAEMON_LABEL.plist"
    retire_daemon
    if system && launchctl print "$(launchd_domain)" >/dev/null 2>&1; then
      load_agent "$agents/$DAEMON_LABEL.plist" "$DAEMON_LABEL"
      load_agent "$agents/$UI_LABEL.plist" "$UI_LABEL"
    elif system; then
      echo "No GUI session here: the login items start when you next log in." >&2
    fi
    echo "Login items: $UI_LABEL, $DAEMON_LABEL (daemon log: $logs/daemon.log)"
  else
    retire_daemon
    install_daemon "$app"
    if [ "$INSTALL_KIND" = server ]; then
      [ -z "$UI_LABEL" ] || rm -f "$(autostart_entry)"
      remove_menu_entry
    else
      install_tray "$app"
      install_menu_entry "$app"
    fi
  fi
}

sed_value() { printf '%s' "$1" | sed -e 's/[\\|&]/\\&/g'; }

plist_value() {
  local v=${1//&/&amp;}
  v=${v//</&lt;} v=${v//>/&gt;}
  sed_value "$v"
}

unit_quoted() {
  local v=${1//\\/\\\\}
  v=${v//\"/\\\"} v=${v//%/%%}
  if [ -n "${2:-}" ]; then v=${v//\$/\$\$}; fi
  printf '"%s"' "$v"
}

user_session() {
  systemctl --user show-environment >/dev/null 2>&1 && return 0
  [ "${XDG_RUNTIME_DIR:-}" != "/run/user/$(id -u)" ] || return 1
  XDG_RUNTIME_DIR="/run/user/$(id -u)"
  export XDG_RUNTIME_DIR
  systemctl --user show-environment >/dev/null 2>&1
}

no_daemon_to_keep() {
  local units user
  units=$(units_dir) user=$(id -un)
  [ -f "$units/$DAEMON_LABEL" ] || { [ -n "${RETIRED_DAEMON_LABEL:-}" ] && [ -f "$units/$RETIRED_DAEMON_LABEL" ]; } || return 0
  die "$user's daemon is a systemd user unit, but $user's session can't be reached here (not at /run/user/$(id -u) either)," \
    "so the daemon can't be restarted on the new version: nothing is changed. Run it again while $user is logged in," \
    "or with $user's session kept running (\`sudo loginctl enable-linger $user\`)"
}

manager_config() {
  local v
  v=$(systemctl --user show-environment 2>/dev/null | sed -n 's/^XDG_CONFIG_HOME=//p')
  case $v in "\$'"*) v="" ;; esac
  printf '%s' "$v"
}

units_dir() {
  local conf=${XDG_CONFIG_HOME:-}
  if system && user_session; then conf=$(manager_config); fi
  echo "${conf:-$HOME/.config}/systemd/user"
}

install_daemon() {
  local app=$1 units settled=""
  units=$(units_dir)
  mkdir -p "$units"
  [ -f "$units/$DAEMON_LABEL" ] || [ -n "$retired_disabled" ] && settled=1
  sed -e "s|__NAME__|$(sed_value "${NAME//%/%%}")|" \
    -e "s|__PROGRAM__|$(sed_value "$(unit_quoted "$app/$core_rel" exec)")|" \
    -e "s|__PATH__|$(sed_value "$(unit_quoted "PATH=$(daemon_path)")")|" \
    "$here/daemon.service.in" > "$units/$DAEMON_LABEL"
  if system; then
    if ! user_session; then
      echo "No systemd user session here: start the daemon yourself with \`$COMMAND daemon\`." >&2
      return 0
    fi
    systemctl --user daemon-reload
    [ -z "$settled" ] && systemctl --user enable "$DAEMON_LABEL"
    systemctl --user restart "$DAEMON_LABEL"
    daemon_notes
  fi
  echo "Login item: $DAEMON_LABEL (log: journalctl --user -u $DAEMON_LABEL)"
}

retired_disabled=""
retire_daemon() {
  local old=${RETIRED_DAEMON_LABEL:-} item
  [ -n "$old" ] || return 0
  if [ "$OS" = macos ]; then
    item="$HOME/Library/LaunchAgents/$old.plist"
    [ -f "$item" ] || return 0
    if system; then
      stop_agent "$old"
      if disabled "$old"; then launchctl disable "$(launchd_domain)/$DAEMON_LABEL"; fi
    fi
    rm -f "$item" "$HOME/Library/Logs/$FOLDER/scheduler.log"
  else
    item="$(units_dir)/$old"
    [ -f "$item" ] || return 0
    if system && user_session; then
      systemctl --user is-enabled --quiet "$old" 2>/dev/null || retired_disabled=1
      systemctl --user disable --now "$old" 2>/dev/null || true
    fi
    rm -f "$item"
  fi
}

daemon_notes() {
  local conf
  conf=$(manager_config)
  if [ "${XDG_CONFIG_HOME:-$HOME/.config}" != "${conf:-$HOME/.config}" ]; then
    echo "Note: XDG_CONFIG_HOME is ${XDG_CONFIG_HOME:-unset} here but ${conf:-unset} for systemd's user session," \
      "so the daemon would read another config folder than \`$COMMAND\` here. Set it the same for both" \
      "(e.g. in ~/.config/environment.d/), log in again, and reinstall." >&2
  fi
  if { [ "$INSTALL_KIND" = server ] || ! graphical_session; } &&
    [ "$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)" = no ]; then
    echo "Note: the daemon runs only while you're logged in. To run routines when you're not," \
      "keep your user session running: \`sudo loginctl enable-linger $(id -un)\`." >&2
  fi
}

autostart_entry() { echo "${XDG_CONFIG_HOME:-$HOME/.config}/autostart/$UI_LABEL"; }

entry_hidden() {
  grep -Eq '^[[:space:]]*(Hidden[[:space:]]*=[[:space:]]*true|X-GNOME-Autostart-enabled[[:space:]]*=[[:space:]]*false)' "$1"
}

install_tray() {
  local app=$1 exe entry hidden=""
  exe="$app/bin/autonomator-tray" entry=$(autostart_entry)
  [ -n "$UI_LABEL" ] && [ -x "$exe" ] || return 0
  mkdir -p "$(dirname "$entry")"
  if [ -f "$entry" ] && entry_hidden "$entry"; then hidden=1; fi
  sed -e "s|__NAME__|$(sed_value "$NAME")|g" -e "s|__PROGRAM__|$(sed_value "$(desktop_quoted "$exe")")|" \
    -e "s|__ICON__|$(sed_value "$app/share/$FOLDER/tray/app.png")|" \
    "$here/tray.desktop.in" > "$entry"
  [ -z "$hidden" ] || echo "Hidden=true" >> "$entry"
  local started=""
  if system; then
    stop_tray "$exe"
    start_tray "$exe" && started=1
  fi
  echo "Login item: $UI_LABEL (the tray, in desktop sessions${started:+; started})"
}

menu_entry() { echo "${XDG_DATA_HOME:-$HOME/.local/share}/applications/$COMMAND.desktop"; }

windows_app_id() { echo "${BUNDLE_ID:-$COMMAND}.windows"; }

windows_entry() { echo "${XDG_DATA_HOME:-$HOME/.local/share}/applications/$(windows_app_id).desktop"; }

install_menu_entry() {
  local app=$1 exe entry
  exe="$app/bin/autonomator-tray" entry=$(menu_entry)
  [ -x "$exe" ] || return 0
  mkdir -p "$(dirname "$entry")"
  sed -e "s|__NAME__|$(sed_value "$NAME")|g" -e "s|__PROGRAM__|$(sed_value "$(desktop_quoted "$exe")")|" \
    -e "s|__ICON__|$(sed_value "$app/share/$FOLDER/tray/app.png")|" \
    "$here/app.desktop.in" > "$entry"
  sed -e "s|__NAME__|$(sed_value "$NAME")|g" -e "s|__PROGRAM__|$(sed_value "$(desktop_quoted "$exe")")|" \
    -e "s|__ICON__|$(sed_value "$app/share/$FOLDER/tray/app.png")|" -e "s|__APP_ID__|$(sed_value "$(windows_app_id)")|" \
    "$here/windows.desktop.in" > "$(windows_entry)"
  refresh_menu "$(dirname "$entry")"
  echo "App menu: $entry"
}

remove_menu_entry() {
  local entry
  entry=$(menu_entry)
  [ -f "$entry" ] || [ -f "$(windows_entry)" ] || return 0
  rm -f "$entry" "$(windows_entry)"
  refresh_menu "$(dirname "$entry")"
}

refresh_menu() {
  if system && command -v update-desktop-database >/dev/null; then
    update-desktop-database "$1" >/dev/null 2>&1 || true
  fi
}

desktop_quoted() {
  local v=${1//\\/\\\\\\\\}
  v=${v//\"/\\\\\"} v=${v//\`/\\\\\`} v=${v//\$/\\\\\$} v=${v//%/%%}
  printf '"%s"' "$v"
}

exe_pids() {
  local exe p target
  exe="$(cd "$(dirname "$1")" 2>/dev/null && pwd -P)/$(basename "$1")"
  for p in /proc/[0-9]*; do
    target=$(readlink "$p/exe" 2>/dev/null) || continue
    [ "${target% (deleted)}" = "$exe" ] && echo "${p#/proc/}"
  done
  return 0
}

tray_env=()

stop_tray() {
  local exe=$1 pid pids
  pids=$(exe_pids "$exe")
  [ -n "$pids" ] || return 0
  for pid in $pids; do
    if [ ${#tray_env[@]} -eq 0 ]; then
      mapfile -d '' tray_env < "/proc/$pid/environ" 2>/dev/null || tray_env=()
    fi
    kill "$pid" 2>/dev/null || true
  done
  for _ in $(seq 1 20); do
    [ -n "$(exe_pids "$exe")" ] || return 0
    sleep 0.5
  done
  for pid in $(exe_pids "$exe"); do kill -9 "$pid" 2>/dev/null || true; done
}

close_windows() {
  local pid
  for pid in $(exe_pids "$1"); do kill "$pid" 2>/dev/null || true; done
}

graphical_session() {
  [ -n "${WAYLAND_DISPLAY:-}${DISPLAY:-}" ] &&
    { [ -n "${DBUS_SESSION_BUS_ADDRESS:-}" ] || [ -S "${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/bus" ]; }
}

start_tray() {
  local exe=$1
  if [ -n "${INVOCATION_ID:-}" ] && start_tray_unit "$exe"; then
    return 0
  fi
  if [ ${#tray_env[@]} -gt 0 ]; then
    setsid env -i "${tray_env[@]}" "$exe" </dev/null >/dev/null 2>&1 &
  elif graphical_session; then
    setsid "$exe" </dev/null >/dev/null 2>&1 &
  else
    return 1
  fi
}

start_tray_unit() {
  local exe=$1 unit
  command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1 || return 1
  if [ -n "$UI_LABEL" ] && command -v systemd-escape >/dev/null 2>&1; then
    unit="app-$(systemd-escape "${UI_LABEL%.desktop}")@autostart.service"
    if systemctl --user show -p ExecStart --value "$unit" 2>/dev/null | grep -qF "$exe" &&
      systemctl --user start "$unit" >/dev/null 2>&1; then
      return 0
    fi
  fi
  command -v systemd-run >/dev/null 2>&1 || return 1
  local env=()
  [ ${#tray_env[@]} -eq 0 ] || env=(env -i "${tray_env[@]}")
  systemd-run --user --collect --quiet --property=Type=exec \
    --unit="$COMMAND-tray-$(date +%s)" -- "${env[@]}" "$exe" </dev/null >/dev/null 2>&1
}

launchd_domain() { echo "gui/$(id -u)"; }
disabled() {
  local list
  list=$(launchctl print-disabled "$(launchd_domain)" 2>/dev/null) || list=""
  grep -Eq "\"$1\" => (disabled|true)" <<<"$list"
}

stop_agent() {
  local job pid out
  job="$(launchd_domain)/$1"
  out=$(launchctl print "$job" 2>/dev/null) || out=""
  pid=$(sed -n 's/^[[:space:]]*pid = \([0-9][0-9]*\)$/\1/p' <<<"$out")
  pid=${pid%%$'\n'*}
  launchctl bootout "$job" 2>/dev/null || true
  [ -n "$pid" ] || return 0
  for _ in $(seq 1 60); do
    kill -0 "$pid" 2>/dev/null || return 0
    sleep 1
  done
}

bootstrap() {
  for _ in 1 2 3 4 5; do
    launchctl bootstrap "$1" "$2" 2>/dev/null && return 0
    sleep 2
  done
  launchctl bootstrap "$1" "$2"
}

load_agent() {
  local plist=$1 label=$2 domain
  domain=$(launchd_domain)
  stop_agent "$label"
  if disabled "$label"; then
    local status=0
    launchctl enable "$domain/$label"
    bootstrap "$domain" "$plist" || status=$?
    launchctl disable "$domain/$label"
    return $status
  fi
  bootstrap "$domain" "$plist"
}

mac_pids() {
  ps -axo pid=,comm= | awk -v exe="$1" '{ pid = $1; sub(/^ *[0-9]+ /, ""); if ($0 == exe) print pid }'
}

stop_copies() {
  local pid
  for pid in $(mac_pids "$1"); do kill "$pid" 2>/dev/null || true; done
  for _ in $(seq 1 20); do
    [ -n "$(mac_pids "$1")" ] || return 0
    sleep 0.5
  done
  for pid in $(mac_pids "$1"); do kill -9 "$pid" 2>/dev/null || true; done
}

stop_items() {
  system || return 0
  if [ "$OS" = macos ]; then
    stop_agent "$UI_LABEL"
    stop_copies "$1/Contents/MacOS/AutonomatorUI"
    stop_copies "$1/Contents/MacOS/AutomatorUI"
    stop_agent "$DAEMON_LABEL"
    [ -z "${RETIRED_DAEMON_LABEL:-}" ] || stop_agent "$RETIRED_DAEMON_LABEL"
  else
    local n
    for n in autonomator automator; do
      stop_tray "$1/bin/$n-tray"
      close_windows "$1/bin/$n-windows"
    done
    systemctl --user stop "$DAEMON_LABEL" ${RETIRED_DAEMON_LABEL:+"$RETIRED_DAEMON_LABEL"} 2>/dev/null || true
  fi
}

uninstall_app() {
  local core="$root/$core_rel"
  [ -x "$core" ] || die "$root isn't an installed $NAME (no $core_rel): nothing removed"
  stop_items "$root"
  retire_daemon
  if [ "$OS" = macos ]; then
    rm -f "$HOME/Library/LaunchAgents/$UI_LABEL.plist" "$HOME/Library/LaunchAgents/$DAEMON_LABEL.plist"
  else
    if system; then systemctl --user disable "$DAEMON_LABEL" 2>/dev/null || true; fi
    rm -f "$(units_dir)/$DAEMON_LABEL"
    [ -z "$UI_LABEL" ] || rm -f "$(autostart_entry)"
    remove_menu_entry
    if system; then systemctl --user daemon-reload 2>/dev/null || true; fi
  fi
  if [ -n "$purge" ]; then
    local data
    data=$("$core" ${config:+--config "$config"} paths --json | sed -n 's/^  "data": "\(.*\)",*$/\1/p' |
      sed -e 's/\\u0026/\&/g; s/\\u003c/</g; s/\\u003e/>/g; s/\\"/"/g; s/\\\\/\\/g')
    if [ -n "$data" ] && [ -d "$data" ]; then echo "Removing $data"; rm -rf "$data"; fi
    if [ "$OS" = macos ]; then rm -rf "$HOME/Library/Logs/$FOLDER"; fi
    if system && [ "$INSTALL_KIND" != server ]; then purge_secrets; fi
  fi
  local link="$BIN_DIR/$COMMAND" target
  if [ -L "$link" ]; then
    target=$(readlink "$link")
    if [ "$(cd "$(dirname "$target")" 2>/dev/null && pwd -P)/$(basename "$target")" = "$(cd "$(dirname "$core")" && pwd -P)/$(basename "$core")" ]; then
      rm -f "$link"
    fi
  fi
  local mux="$HOME/.ssh/$COMMAND"
  if [ -d "$mux" ]; then
    find "$mux" -maxdepth 1 -type s -exec rm -f {} + 2>/dev/null || true
    rmdir "$mux" 2>/dev/null || true
  fi
  rm -rf "$root"
  echo "Uninstalled $NAME $VERSION."
}

purge_secrets() {
  local left="" n=0
  if [ "$OS" = macos ]; then
    while security delete-generic-password -s "$KEYCHAIN_SERVICE" >/dev/null 2>&1; do n=$((n + 1)); done
    if security find-generic-password -s "$KEYCHAIN_SERVICE" >/dev/null 2>&1; then
      left="is the Keychain locked? Remove them in Keychain Access, or with \`security delete-generic-password -s $KEYCHAIN_SERVICE\`"
    fi
  elif command -v secret-tool >/dev/null; then
    secret-tool clear service "$KEYCHAIN_SERVICE" 2>/dev/null || true
    if [ -n "$(secret-tool search service "$KEYCHAIN_SERVICE" 2>/dev/null)" ]; then
      left="is the keyring locked? Remove them with \`secret-tool clear service $KEYCHAIN_SERVICE\`"
    fi
  else
    return 0
  fi
  if [ -n "$left" ]; then
    echo "Some of the app's secrets ($KEYCHAIN_SERVICE) couldn't be removed: $left." >&2
  else
    echo "Removed the app's secrets ($KEYCHAIN_SERVICE)"
  fi
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then main "$@"; fi
