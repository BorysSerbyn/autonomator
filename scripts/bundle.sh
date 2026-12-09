#!/usr/bin/env bash
set -euo pipefail
core=$1 ui=$2 out=$3 identity=$4 env=$5
scripts="$(cd "$(dirname "$0")" && pwd)"
src="$scripts/../autonomator-ui/Resources"
templates=${TEMPLATES:-$scripts/../templates} logo=${LOGO:-$src/Logo}
# shellcheck source=/dev/null
. "$env"
app="$out/$NAME.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$ui" "$app/Contents/MacOS/AutonomatorUI"
cp "$core" "$app/Contents/MacOS/$COMMAND"
res="$app/Contents/Resources"
cp "$logo/glyph.svg" "$logo/dot.svg" "$logo/AppIcon.icns" "$res/"
if [ -d "$templates" ]; then cp -R "$templates" "$res/templates"; else mkdir "$res/templates"; fi
cp "$scripts/install-app.sh" "$scripts/launchagent.plist.in" "$scripts/scheduler.plist.in" "$res/"
cp "$env" "$res/install.env"
cp "$scripts/../LICENSE.md" "$res/LICENSE.md"
sed -e "s|__SHORT_VERSION__|${VERSION%%-*}|g" -e "s|__VERSION__|$VERSION|g" -e "s|__BUNDLE_ID__|$BUNDLE_ID|g" \
  -e "s|__NAME__|$NAME|g" -e "s|__COMMAND__|$COMMAND|g" "$src/Info.plist" > "$app/Contents/Info.plist"
xattr -cr "$app"
# shellcheck disable=SC2086
codesign --force ${SIGN_FLAGS:-} --entitlements "$scripts/entitlements.plist" --sign "$identity" --identifier "$BUNDLE_ID" \
  "$app/Contents/MacOS/$COMMAND"
# shellcheck disable=SC2086
codesign --force ${SIGN_FLAGS:-} --entitlements "$scripts/entitlements.plist" --sign "$identity" "$app"
echo "$app"
