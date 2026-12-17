#!/usr/bin/env bash
set -euo pipefail
tag=${1:?usage: homebrew.sh <tag> <dist-dir> <tap-dir>} dist=$2 tap=$3
here="$(cd "$(dirname "$0")" && pwd)"
v=${tag#v}
repo=$(sed -n 's/^REPO=//p' "$here/../install.sh")

if [ -n "${RELEASE_ASSETS:-}" ]; then
  assets=$(cat "$RELEASE_ASSETS")
else
  assets=$(gh api "repos/$repo/releases/tags/$tag" --jq '.assets[] | "\(.name) \(.url)"')
fi
url_of() {
  local u
  u=$(awk -v n="$1" '$1 == n { print $2 }' <<<"$assets")
  [ -n "$u" ] || { echo "homebrew.sh: release $tag has no $1" >&2; exit 1; }
  echo "$u"
}
sha_of() {
  local s
  s=$(awk -v n="$1" '{ x = $2; sub(/^\*/, "", x) } x == n { print $1 }' "$dist/SHA256SUMS")
  [ -n "$s" ] || { echo "homebrew.sh: SHA256SUMS doesn't list $1" >&2; exit 1; }
  echo "$s"
}
macos_zip="autonomator-$v-macos.zip"
macos_env=$(unzip -p "$dist/$macos_zip" "Autonomator.app/Contents/Resources/install.env")
amd64_tar="autonomator-$v-linux-amd64.tar.gz" arm64_tar="autonomator-$v-linux-arm64.tar.gz"
linux_env=$(tar -xzOf "$dist/$amd64_tar" "${amd64_tar%.tar.gz}/share/autonomator/install.env")
env_val() { sed -n "s/^$2=//p" <<<"$1"; }

mkdir -p "$tap/Casks" "$tap/Formula"
sed -e "s|__TAG__|$tag|g" -e "s|__VERSION__|$v|g" -e "s|__REPO__|$repo|g" \
  -e "s|__MACOS_URL__|$(url_of "$macos_zip")|g" -e "s|__MACOS_SHA256__|$(sha_of "$macos_zip")|g" \
  -e "s|__UI_LABEL__|$(env_val "$macos_env" UI_LABEL)|g" -e "s|__DAEMON_LABEL__|$(env_val "$macos_env" DAEMON_LABEL)|g" -e "s|__RETIRED_DAEMON_LABEL__|$(env_val "$macos_env" RETIRED_DAEMON_LABEL)|g" \
  -e "s|__KEYCHAIN_SERVICE__|$(env_val "$macos_env" KEYCHAIN_SERVICE)|g" \
  "$here/../packaging/homebrew/autonomator.cask.rb.in" > "$tap/Casks/autonomator.rb"
sed -e "s|__TAG__|$tag|g" -e "s|__VERSION__|$v|g" -e "s|__REPO__|$repo|g" \
  -e "s|__AMD64_URL__|$(url_of "$amd64_tar")|g" -e "s|__AMD64_SHA256__|$(sha_of "$amd64_tar")|g" \
  -e "s|__ARM64_URL__|$(url_of "$arm64_tar")|g" -e "s|__ARM64_SHA256__|$(sha_of "$arm64_tar")|g" \
  -e "s|__DAEMON_LABEL__|$(env_val "$linux_env" DAEMON_LABEL)|g" -e "s|__UI_LABEL__|$(env_val "$linux_env" UI_LABEL)|g" \
  "$here/../packaging/homebrew/autonomator.formula.rb.in" > "$tap/Formula/autonomator.rb"
echo "$tap/Casks/autonomator.rb"
echo "$tap/Formula/autonomator.rb"
