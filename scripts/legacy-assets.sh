#!/usr/bin/env bash
# Copies a release's artifacts under the app's former folder name, for an app
# that was renamed (FORMER_FOLDER in the former.env beside its install.sh): <FOLDER>-<v>-<platform>
# is also <FORMER_FOLDER>-<v>-<platform>, the same bytes. A version installed
# under the former names updates by looking for its artifact under the
# former name (it names them after its own folder), in the release its
# repository's latest page leads to; it then checks it against SHA256SUMS
# (written after this, so the copies are listed) and runs the installer in
# it, which replaces that install with this one (scripts/install-app.sh).
# Usage: legacy-assets.sh <dist-dir> [installer]  (default: ./install.sh)
#
# When to drop this: once no install under the former names is left to
# update (process-automator 4.0.x and older: they're the only versions that
# look for these names). Their installs can still move with the one-line
# install.sh afterwards, which replaces them all the same.
set -euo pipefail
dist=${1:?usage: legacy-assets.sh <dist-dir> [installer]}
installer=${2:-$(cd "$(dirname "$0")/.." && pwd)/install.sh}
former_env="$(dirname "$installer")/former.env"
[ -f "$former_env" ] || exit 0
folder=$(sed -n 's/^FOLDER=//p' "$installer" | tr -d '"') former=$(sed -n 's/^FORMER_FOLDER=//p' "$former_env" | tr -d '"')
[ -n "$former" ] && [ "$former" != "$folder" ] || exit 0
shopt -s nullglob
copied=0
for f in "$dist/$folder"-[0-9]*-macos.zip "$dist/$folder"-[0-9]*-linux-*.tar.gz "$dist/$folder"-[0-9]*-windows-*.zip; do
  name=$(basename "$f")
  cp "$f" "$dist/$former-${name#"$folder"-}"
  echo "legacy-assets: $name also as $former-${name#"$folder"-}"
  copied=$((copied + 1))
done
[ "$copied" -gt 0 ] || { echo "legacy-assets: no $folder-<version>-… artifacts in $dist" >&2; exit 1; }
