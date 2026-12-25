#!/usr/bin/env bash
set -euo pipefail
usage="usage: SIGN_P12=<cert.p12> SIGN_P12_PASSWORD=<password> with-signing-cert.sh <command>..."
p12=${SIGN_P12:?$usage} password=${SIGN_P12_PASSWORD:-}
[[ $# -gt 0 ]] || { echo "$usage" >&2; exit 1; }
unset SIGN_P12 SIGN_P12_PASSWORD
tmp=$(mktemp -d)
keychain="$tmp/release.keychain-db" pw=$(uuidgen)
original=$(security list-keychains -d user | tr -d '"' | xargs)
# shellcheck disable=SC2086
trap 'security list-keychains -d user -s $original; security delete-keychain "$keychain" 2>/dev/null; rm -rf "$tmp"' EXIT
security create-keychain -p "$pw" "$keychain"
security set-keychain-settings -lut 3600 "$keychain"
security unlock-keychain -p "$pw" "$keychain"
security import "$p12" -k "$keychain" -P "$password" -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k "$pw" "$keychain" >/dev/null
# shellcheck disable=SC2086
security list-keychains -d user -s "$keychain" $original
SIGN_IDENTITY=$(security find-identity -p codesigning "$keychain" | sed -n 's/^ *1) \([0-9A-F]\{40\}\) .*/\1/p')
[[ -n $SIGN_IDENTITY ]] || { echo "with-signing-cert: no code-signing identity in $p12" >&2; exit 1; }
export SIGN_IDENTITY
"$@"
