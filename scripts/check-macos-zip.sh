#!/usr/bin/env bash
set -euo pipefail
usage="usage: check-macos-zip.sh <zip> <version> [<previous release's zip>]"
zip=${1:?$usage} version=${2:?$usage} previous=${3:-}
die() { echo "check-macos-zip: $*" >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

signers() {
  local zip=$1 dir=$2 program
  mkdir -p "$dir"
  unzip -q "$zip" '*.app/Contents/MacOS/*' '*.app/Contents/Resources/install.env' -d "$dir" || die "can't read $(basename "$zip")"
  for program in "$dir"/*.app/Contents/MacOS/*; do
    python3 -I -c 'import struct, sys
program = open(sys.argv[1], "rb").read()
name = sys.argv[1].rsplit("/", 1)[1]
if struct.unpack("<II", program[:8]) != (0xFEEDFACF, 0x0100000C):
    sys.exit(f"check-macos-zip: {name} is not built for Apple silicon")
at = program.rfind(b"\xfa\xde\x0b\x01")
length = struct.unpack(">I", program[at + 4:at + 8])[0] if at >= 0 else 0
if length <= 8:
    sys.exit(f"check-macos-zip: {name} is not signed with a certificate")
sys.stdout.buffer.write(program[at + 8:at + length])' "$program" > "$dir/signature" || exit 1
    openssl pkcs7 -inform DER -in "$dir/signature" -print_certs 2>/dev/null | sed -n '/BEGIN/,/END/p' > "$dir/certificates"
    [ -s "$dir/certificates" ] || die "$(basename "$program") has no signing certificate"
    sha256sum < "$dir/certificates"
  done | sort -u
}

now=$(signers "$zip" "$tmp/now") || exit 1
[ "$(wc -l <<<"$now")" = 1 ] || die "the programs in $(basename "$zip") don't have one signer"
built=$(sed -n 's/^VERSION=//p' "$tmp"/now/*.app/Contents/Resources/install.env | tr -d '"')
[ "$built" = "$version" ] || die "$(basename "$zip") is version $built, not $version"
if [ -n "$previous" ]; then
  was=$(signers "$previous" "$tmp/previous") || exit 1
  [ "$was" = "$now" ] || die "$(basename "$zip") is signed differently from $(basename "$previous"), so macOS would drop every permission granted to the app"
fi
echo "check-macos-zip: $(basename "$zip"): $version, Apple silicon, signed${previous:+ as $(basename "$previous") was}"
