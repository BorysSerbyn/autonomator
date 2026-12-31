#!/usr/bin/env bash
# Installs the app (NAME below) from its latest release (macOS or Linux),
# then offers first-run setup (a provider, templates, sign-ins).
#
#   ./install.sh                         from a checkout
#   curl -fsSL https://github.com/<REPO>/releases/latest/download/install.sh | bash
#                                        public releases (PUBLIC=1)
#   gh api repos/<REPO>/contents/install.sh \
#     -H 'Accept: application/vnd.github.raw' | bash
#                                        private releases
#
# Options:
#   --version <vX.Y.Z>   install that release instead of the latest
#   --from <archive>     install a local artifact (verified against a
#                        SHA256SUMS next to it when there is one)
#   --yes                ask nothing (no terminal needed); a provider and
#                        the rest of setup are left to `<COMMAND> setup`
#                        (or `setup --json` for an LLM)
#   --files-only         only files: no login items started, no keychain (tests)
#   --server             (Linux) install a server: the CLI and the daemon,
#                        no tray or window; secrets in a file, sign-ins
#                        without a browser here
#   --relay              (Linux) install or update only the relay
#                        (autono-relay, beside the CLI's folder) and its
#                        examples; nothing of the app, no service
# Environment: INSTALL_DIR, BIN_DIR (see scripts/install-app.sh). Public
# releases are downloaded with curl, signed in to nothing. Private ones are
# read with GH_TOKEN or GITHUB_TOKEN, else the first account the GitHub CLI is
# signed in to that can read them (the active one first, then the others).
#
# It downloads the artifact for this platform and its release's SHA256SUMS,
# checks the checksum and, on macOS, the app's notarized Developer ID
# signature by TEAM_ID, then runs the artifact's own installer
# (install-app.sh), the one `make install` and `<COMMAND> update` run.
set -euo pipefail

REPO=BorysSerbyn/autonomator
TEAM_ID=
NAME="Autonomator"
COMMAND=autono
FOLDER=autonomator
PUBLIC=1

WEB=https://github.com
API=https://api.github.com

main() {
  local version="" from="" yes="" files_only="" server="" relay=""
  while [ $# -gt 0 ]; do
    case $1 in
      --version|--from)
        [ $# -ge 2 ] || die "$1 needs a value (see --help)"
        if [ "$1" = --version ]; then version=$2; else from=$2; fi
        shift 2 ;;
      --yes) yes=1; shift ;;
      --files-only) files_only=1; shift ;;
      --server) server=1; shift ;;
      --relay) relay=1; shift ;;
      -h|--help)
        if [ -f "$0" ]; then sed -n '2,/^set -euo/p' "$0" | sed '$d; s/^# \{0,1\}//'
        else echo "Options: --version <vX.Y.Z>, --from <archive>, --yes, --files-only, --server, --relay (the script's header says more)"; fi
        exit 0 ;;
      *) die "unknown option $1 (see --help)" ;;
    esac
  done

  local os arch
  case $(uname -s) in
    Darwin) os=macos ;;
    Linux) os=linux ;;
    *) die "$NAME runs on macOS and Linux, not $(uname -s)" ;;
  esac
  case $(uname -m) in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) die "no release for $(uname -m) processors" ;;
  esac
  [ "$os/$arch" != macos/amd64 ] || die "$NAME needs a Mac with Apple silicon: there's no release for Intel Macs"
  [ -z "$server" ] || [ "$os" = linux ] || die "--server is for Linux: a Mac is installed as a desktop (without --server)"
  [ -z "$relay" ] || [ "$os" = linux ] || die "the relay runs on Linux: there's no relay for $(uname -s)"
  [ -z "$relay" ] || [ -z "$server" ] || die "--relay installs only the relay: install a server apart (--server, without --relay)"
  prerequisites "$os" "$from" "${server:-$relay}"
  [ -n "$from" ] || [ -n "$PUBLIC" ] || pick_token

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  local archive sums=""
  if [ -n "$from" ]; then
    [ -f "$from" ] || die "no such file: $from"
    archive=$from
    [ -f "$(dirname "$from")/SHA256SUMS" ] && sums="$(dirname "$from")/SHA256SUMS"
  else
    version=${version:-$(latest_tag)}
    [ -n "$version" ] || no_release "$REPO has no releases yet"
    local v=${version#v} name
    if [ -n "$relay" ]; then name="autono-relay-$v-linux-$arch.tar.gz"
    elif [ "$os" = macos ]; then name="$FOLDER-$v-macos.zip"
    else name="$FOLDER-$v-linux-$arch.tar.gz"; fi
    say "Downloading ${relay:+the relay of }$NAME $v ($name)…"
    download "v$v" "$name"
    download "v$v" SHA256SUMS
    archive="$tmp/$name" sums="$tmp/SHA256SUMS"
  fi

  if [ -n "$sums" ]; then
    verify_sum "$archive" "$sums"
  else
    say "warning: no SHA256SUMS next to $archive: its checksum isn't checked"
  fi

  mkdir "$tmp/unpacked"
  case $archive in
    *.zip) ditto -x -k "$archive" "$tmp/unpacked" ;;
    *.tar.gz) tar -xzf "$archive" -C "$tmp/unpacked" ;;
    *) die "$archive: expected a .zip (macOS) or .tar.gz (Linux)" ;;
  esac
  if [ -n "$relay" ]; then install_relay "$archive" "$tmp/unpacked"; return; fi
  local installer
  installer=$(find "$tmp/unpacked" -name install-app.sh -type f | head -n 1)
  [ -n "$installer" ] || die "$archive has no installer (install-app.sh)"
  if [ "$os" = macos ]; then verify_app "$(cd "$(dirname "$installer")/../.." && pwd)"; fi

  bash "$installer" install ${files_only:+--files-only} ${server:+--server}

  local cli="${BIN_DIR:-$HOME/.local/bin}/$COMMAND"
  case ":$PATH:" in
    *":$(dirname "$cli"):"*) ;;
    *) say "Note: $(dirname "$cli") isn't on your PATH; add it to use \`$COMMAND\` by name." ;;
  esac
  if [ -z "$yes" ] && have_tty; then
    with_daemon "$cli" first_run "$cli" || true
  else
    next_steps
  fi
}

next_steps() {
  say "Next: \`$COMMAND setup\` sets up a provider to run prompts on, sign-ins and what's installed (\`$COMMAND setup --json\` lists what's left)."
}

say() { echo "$*" >&2; }
die() { echo "install.sh: $*" >&2; exit 1; }

no_release() {
  die "$1. Build it from a checkout of the repository instead: \`make install\` (docs/Guides/Getting started.md, 'Building it from the checkout', says what it needs)"
}
have() { command -v "$1" >/dev/null 2>&1; }

have_tty() { { : < /dev/tty > /dev/tty; } 2>/dev/null; }

prerequisites() {
  local os=$1 from=$2 server=$3 missing=()
  if [ -n "$from" ]; then :
  elif [ -n "$PUBLIC" ]; then have curl || missing+=(curl)
  else have curl || have gh || missing+=("curl (or the GitHub CLI, gh)")
  fi
  if [ "$os" = macos ]; then
    have ditto || missing+=(ditto)
    have codesign || missing+=(codesign)
  else
    have tar || missing+=(tar)
    have sha256sum || have shasum || missing+=(sha256sum)
    [ -n "$server" ] || have secret-tool || say "Note: secret-tool isn't installed; sign-ins need it to keep their secrets (package libsecret-tools)."
  fi
  if [ ${#missing[@]} -gt 0 ]; then die "missing: ${missing[*]}"; fi
}

install_relay() {
  local archive=$1 tree bin=${BIN_DIR:-$HOME/.local/bin} share=${XDG_DATA_HOME:-$HOME/.local/share}/autono-relay was=""
  tree=$(find "$2" -path '*/bin/autono-relay' -type f | head -n 1)
  [ -n "$tree" ] || die "$archive has no relay (bin/autono-relay)"
  tree=$(dirname "$(dirname "$tree")")
  mkdir -p "$bin" "$share"
  [ ! -x "$bin/autono-relay" ] || was=$("$bin/autono-relay" version 2>/dev/null) || was=""
  cp "$tree/bin/autono-relay" "$bin/.autono-relay.new"
  chmod 755 "$bin/.autono-relay.new"
  mv -f "$bin/.autono-relay.new" "$bin/autono-relay"
  rm -rf "$share/examples"
  cp -R "$tree/share/autono-relay/examples" "$share/examples"
  cp "$tree/share/autono-relay/LICENSE.md" "$share/"
  local v
  v=$(basename "$archive" .tar.gz) v=${v#autono-relay-} v=${v%-linux-*}
  if [ -n "$was" ]; then say "Updated autono-relay from $was to $v in $bin (restart it where it runs)."
  else say "Installed autono-relay $v in $bin."; fi
  case ":$PATH:" in
    *":$bin:"*) ;;
    *) say "Note: $bin isn't on your PATH; add it to use \`autono-relay\` by name." ;;
  esac
  say "Examples to run it (a container, a systemd unit): $share/examples"
  say "Next: \`autono-relay setup\` makes its key and asks its address, its admin and its cores."
}

provider_chosen() {
  "$1" providers list --json 2>/dev/null | grep -q '"name":' ||
    "$1" settings get llm.needs-provider --json 2>/dev/null | grep -q '"isDefault": *false'
}

first_run() {
  local cli=$1 steps="a provider, sign-ins, trusting what's installed" answer
  if ! provider_chosen "$cli"; then
    "$cli" setup --provider < /dev/tty > /dev/tty 2>&1 || true
    "$cli" pages install < /dev/tty > /dev/tty 2>&1 || true
    "$cli" templates install < /dev/tty > /dev/tty 2>&1 || true
    steps="sign-ins, trusting what's installed"
  fi
  printf 'Set it up now (%s)? [Y/n] ' "$steps" > /dev/tty
  read -r answer < /dev/tty || answer=n
  case $answer in
    n|N|no|No) next_steps ;;
    *) "$cli" setup < /dev/tty > /dev/tty 2>&1 || true ;;
  esac
}

daemon_up() { "$1" setup --json >/dev/null 2>&1; }

with_daemon() {
  local cli=$1 daemon="" status=0
  shift
  if ! daemon_up "$cli"; then
    "$cli" daemon >/dev/null 2>&1 </dev/null &
    daemon=$!
    for _ in $(seq 50); do daemon_up "$cli" && break; sleep 0.2; done
  fi
  "$@" || status=$?
  if [ -n "$daemon" ]; then kill "$daemon" 2>/dev/null; wait "$daemon" 2>/dev/null || true; fi
  return $status
}

token() { echo "${GH_TOKEN:-${GITHUB_TOKEN:-}}"; }

pick_token() {
  [ -z "$(token)" ] && have gh || return 0
  local t login tried=()
  if t=$(gh auth token --hostname github.com 2>/dev/null) && [ -n "$t" ]; then
    if can_read "$t"; then export GH_TOKEN=$t; return 0; fi
    login=$(gh auth status --hostname github.com --active --json hosts --jq '.hosts["github.com"][0].login' 2>/dev/null) || login=""
    tried+=("${login:-the active account}")
  fi
  for login in $(gh auth status --hostname github.com --json hosts --jq '.hosts["github.com"][] | select(.active | not) | .login' 2>/dev/null); do
    t=$(gh auth token --hostname github.com --user "$login" 2>/dev/null) && [ -n "$t" ] || continue
    if can_read "$t"; then export GH_TOKEN=$t; return 0; fi
    tried+=("$login")
  done
  if [ ${#tried[@]} -gt 0 ]; then
    local names
    names=$(printf ', %s' "${tried[@]}")
    die "can't read $REPO's releases: none of the GitHub accounts gh is signed in to (${names#, }) can read it (or GitHub can't be reached); sign in to one that can (\`gh auth login\`), or set GH_TOKEN"
  fi
}

can_read() { GH_TOKEN=$1 gh api "repos/$REPO" --silent >/dev/null 2>&1; }

use_gh() { have gh && gh auth status --hostname github.com >/dev/null 2>&1; }

api() {
  local t
  t=$(token)
  curl -fsSL -H "Accept: application/vnd.github+json" ${t:+-H "Authorization: Bearer $t"} "$API/repos/$REPO/$1" ||
    die "can't read $REPO's releases: a private repository needs a GitHub sign-in (\`gh auth login\`, or GH_TOKEN)"
}

public_latest_tag() {
  local location url="$WEB/$REPO/releases/latest" hops=0
  while :; do
    location=$(curl -q -sS -o /dev/null -w '%{http_code} %{redirect_url}' "$url") ||
      die "can't reach GitHub to find $NAME's latest release"
    hops=$((hops + 1))
    if [ "$hops" -le 5 ] && [[ $location == 3??\ */releases/latest ]]; then
      url=${location#* }
    else
      break
    fi
  done
  case $location in
    3??\ */releases/tag/*) echo "${location##*/releases/tag/}" ;;
    3??\ *) ;;
    404\ *) die "can't find $NAME's releases: GitHub has no public repository $REPO" ;;
    *) die "can't read $NAME's latest release from GitHub (HTTP ${location%% *})" ;;
  esac
}

latest_tag() {
  if [ -n "$PUBLIC" ]; then
    public_latest_tag
  elif use_gh; then
    gh release view --repo "$REPO" --json tagName --jq .tagName
  else
    api releases/latest | tr ',' '\n' | sed -n 's/^ *"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1
  fi
}

download() {
  local tag=$1 name=$2
  if [ -n "$PUBLIC" ]; then
    local code
    code=$(curl -q -sSL -o "$tmp/$name" -w '%{http_code}' "$WEB/$REPO/releases/download/$tag/$name") ||
      die "can't reach GitHub to download $name"
    case $code in
      200) ;;
      404) no_release "release $tag has no $name" ;;
      *) die "can't download $name from GitHub (HTTP $code)" ;;
    esac
    return
  fi
  if use_gh; then
    gh release download "$tag" --repo "$REPO" --pattern "$name" --dir "$tmp" ||
      no_release "release $tag has no $name"
    return
  fi
  local url t
  url=$(api "releases/tags/$tag" | tr ',{' '\n' | awk -v name="$name" '
    /"url": *"[^"]*\/releases\/assets\/[0-9]+"/ { match($0, /https:[^"]*/); url = substr($0, RSTART, RLENGTH) }
    $0 ~ "\"name\": *\"" name "\"" { print url; exit }')
  [ -n "$url" ] || no_release "release $tag has no $name"
  t=$(token)
  curl -fsSL -H "Accept: application/octet-stream" ${t:+-H "Authorization: Bearer $t"} -o "$tmp/$name" "$url"
}

verify_sum() {
  local file=$1 sums=$2 want got
  want=$(awk -v name="$(basename "$file")" '{ n = $2; sub(/^\*/, "", n) } n == name { print $1; exit }' "$sums")
  [ -n "$want" ] || die "$(basename "$sums") doesn't list $(basename "$file")"
  if have sha256sum; then got=$(sha256sum "$file" | cut -d' ' -f1); else got=$(shasum -a 256 "$file" | cut -d' ' -f1); fi
  [ "$got" = "$want" ] || die "$(basename "$file"): checksum mismatch: not installing it"
  say "Checksum OK."
}

verify_app() {
  local app=$1 team
  codesign --verify --deep --strict "$app" || die "the app's signature doesn't verify: not installing it"
  if [ -z "$TEAM_ID" ] || [ -n "${AUTONO_INSTALL_UNSIGNED:-}" ]; then
    say "Signature OK (not checked against a Developer ID)."
    return
  fi
  team=$(codesign -dv --verbose=2 "$app" 2>&1 | sed -n 's/^TeamIdentifier=//p')
  [ "$team" = "$TEAM_ID" ] || die "the app is signed by team ${team:-none}, not $TEAM_ID: not installing it"
  spctl --assess --type execute "$app" || die "Gatekeeper rejects the app (not notarized?): not installing it"
  say "Signature OK (Developer ID $TEAM_ID, notarized)."
}

main "$@"
