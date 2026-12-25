#!/usr/bin/env bash
set -euo pipefail
part=${1:?usage: release.sh major|minor|patch}
[[ -z $(git status --porcelain) ]] || { echo "release: working tree not clean" >&2; exit 1; }
case $part in major|minor|patch) ;; *) echo "release: unknown part '$part'" >&2; exit 1 ;; esac
if tag=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null); then
  IFS=. read -r major minor patch <<<"${tag#v}"
  case $part in
    major) major=$((major + 1)); minor=0; patch=0 ;;
    minor) minor=$((minor + 1)); patch=0 ;;
    patch) patch=$((patch + 1)) ;;
  esac
  new="v${major}.${minor}.${patch}"
else
  new="v0.1.0"
fi
git tag -a "$new" -m "Release $new"
echo "$new (make publish-macos MACOS_ZIP=<its macOS app> has the Release workflow publish it with the rest; make publish, on a Mac, builds and publishes all of it. Both push the tag)"
