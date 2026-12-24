#!/usr/bin/env bash
set -euo pipefail
scripts="$(cd "$(dirname "$0")" && pwd)"
die() { echo "publish: $*" >&2; exit 1; }

tag=$(git describe --tags --exact-match --match 'v[0-9]*.[0-9]*.[0-9]*' HEAD 2>/dev/null) ||
  die "HEAD has no release tag: tag it with make release PART=major|minor|patch first"
[[ -z $(git status --porcelain) ]] || die "the working tree isn't clean"
version=${tag#v}
url=$(git remote get-url origin)
repo=$(sed -E 's#^(https://[^/]+/|[^:]+:)##; s#\.git$##' <<<"$url")
installer=${INSTALL_SH:-$scripts/../install.sh}
[[ -f $installer ]] || die "no installer at $installer"
lower() { tr '[:upper:]' '[:lower:]'; }
[[ $(sed -n 's/^REPO=//p' "$installer" | tr -d '"' | lower) == "$(lower <<<"$repo")" ]] ||
  die "$installer installs another repository's releases (its REPO isn't $repo): set INSTALL_SH to this app's"

if [[ -z ${GH_TOKEN:-} ]]; then
  for account in $(gh auth status --hostname github.com --json hosts --jq '.hosts["github.com"][].login'); do
    token=$(gh auth token --hostname github.com --user "$account" 2>/dev/null) || continue
    if [[ $(GH_TOKEN=$token gh api "repos/$repo" --jq .permissions.push 2>/dev/null) == true ]]; then
      export GH_TOKEN=$token
      echo "publish: GitHub account $account"
      break
    fi
  done
  [[ -n ${GH_TOKEN:-} ]] || die "no gh account can push to $repo: gh auth login with one that can, or set GH_TOKEN"
fi
! gh release view "$tag" -R "$repo" >/dev/null 2>&1 || die "$repo already has a $tag release"

identity=${SIGN_IDENTITY:-}
if [[ -n ${SIGN_P12:-} ]]; then
  tmp=$(mktemp -d)
  keychain="$tmp/release.keychain-db" pw=$(uuidgen)
  original=$(security list-keychains -d user | tr -d '"' | xargs)
  # shellcheck disable=SC2086
  trap 'security list-keychains -d user -s $original; security delete-keychain "$keychain" 2>/dev/null; rm -rf "$tmp"' EXIT
  security create-keychain -p "$pw" "$keychain"
  security set-keychain-settings -lut 3600 "$keychain"
  security unlock-keychain -p "$pw" "$keychain"
  security import "$SIGN_P12" -k "$keychain" -P "${SIGN_P12_PASSWORD:-}" -T /usr/bin/codesign >/dev/null
  security set-key-partition-list -S apple-tool:,apple: -s -k "$pw" "$keychain" >/dev/null
  # shellcheck disable=SC2086
  security list-keychains -d user -s "$keychain" $original
  identity=$(security find-identity -p codesigning "$keychain" | sed -n 's/^ *1) \([0-9A-F]\{40\}\) .*/\1/p')
  [[ -n $identity ]] || die "no code-signing identity in $SIGN_P12"
fi
[[ -n $identity ]] || die "set SIGN_IDENTITY (an identity in your keychains) or SIGN_P12 (a .p12 file)"

out="$PWD/build/release/$tag"
rm -rf "$out"
export TIMINGS="$PWD/build/release/$tag.timings.tsv"
mkdir -p "$(dirname "$TIMINGS")" && : > "$TIMINGS"
timed() { "$scripts/timed.sh" "$@"; }
if [[ -z ${MACOS_ONLY:-} ]]; then
  for arch in amd64 arm64; do
    timed "package: linux $arch" "make package-linux LINUX_ARCH=$arch SOURCE_DIR= DIST='$out'"
  done
fi
if [[ -z ${MACOS_ONLY:-} && -d relay ]]; then
  for arch in amd64 arm64; do
    timed "package: relay linux $arch" "make package-relay LINUX_ARCH=$arch DIST='$out'"
  done
fi
timed "package: macos" "make package SOURCE_DIR= SIGN_IDENTITY='$identity' DIST='$out'"
installer_ps1="$(dirname "$installer")/install.ps1"
if [[ -z ${MACOS_ONLY:-} && -f $installer_ps1 ]]; then
  timed "package: windows amd64" "make package-windows SOURCE_DIR= INSTALL_PS1='$installer_ps1' DIST='$out'"
fi

zip=$(find "$out" -name "*-$version-macos.zip")
[[ -n $zip ]] || die "no $version macOS artifact in $out (is the build's version $version?)"
designated() { codesign -dr - "$1" 2>&1 | sed -n 's/^designated => //p'; }
previous=$(gh release view -R "$repo" --json tagName --jq .tagName 2>/dev/null || true)
if [[ -n $previous ]]; then
  prev="$out/../$previous-previous"
  rm -rf "$prev" && mkdir -p "$prev"
  if gh release download "$previous" -R "$repo" --pattern '*-macos.zip' --dir "$prev" >/dev/null 2>&1; then
    mkdir "$prev/app" && ditto -x -k "$(find "$prev" -maxdepth 1 -name '*-macos.zip' | head -n 1)" "$prev/app"
    was=$(designated "$(find "$prev/app" -maxdepth 2 -name '*.app' | head -n 1)")
    mkdir "$prev/new" && ditto -x -k "$zip" "$prev/new"
    now=$(designated "$(find "$prev/new" -maxdepth 2 -name '*.app' | head -n 1)")
    if [[ $was != "$now" ]]; then
      [[ -n ${ALLOW_NEW_SIGNER:-} ]] ||
        die "this release is signed differently from $previous, so macOS would drop every permission granted to the app (was: $was; now: $now). Sign it as $previous was, or set ALLOW_NEW_SIGNER=1 if the change is meant"
      echo "publish: signer changed from $previous's (ALLOW_NEW_SIGNER): $was → $now"
    else
      echo "publish: signed as $previous was"
    fi
  else
    echo "publish: warning: can't download $previous's macOS app to compare its signer"
  fi
  rm -rf "$prev"
fi
timed "test: install (macos artifact)" "INSTALL_SH='$installer' '$scripts/test-install.sh' '$zip'"
if [[ -n ${MACOS_ONLY:-} ]]; then
  "$scripts/timed.sh" --summary "$TIMINGS"
  if [[ -n ${DRY_RUN:-} ]]; then
    echo "publish: dry run: $zip built and tested; nothing pushed or uploaded"
    exit 0
  fi
  gh release create "$tag" "$zip" -R "$repo" --draft --title "$tag" --notes "The macOS app, for the Release workflow to publish"
  git push origin "$tag"
  echo "publish: $tag's macOS app is on its draft release; the Release workflow builds the rest and publishes it"
  exit 0
fi
cp "$installer" "$out/install.sh"
if [[ -f $installer_ps1 ]]; then cp "$installer_ps1" "$out/install.ps1"; fi
(cd "$out" && shasum -a 256 -- * > SHA256SUMS && cat SHA256SUMS)

"$scripts/timed.sh" --summary "$TIMINGS"
notes="$out/../$tag.notes.md"
"$scripts/release-notes.sh" "$version" > "$notes"
echo "publish: release notes:"; cat "$notes"
if [[ -n ${DRY_RUN:-} ]]; then
  echo "publish: dry run: $tag built and tested in $out; nothing pushed or published"
  exit 0
fi
git push origin "$tag"
gh release create "$tag" "$out"/* -R "$repo" --verify-tag --title "$tag" --notes-file "$notes" --generate-notes
echo "publish: $tag released on $repo"
