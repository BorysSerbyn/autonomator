#!/usr/bin/env bash
set -euo pipefail
first=0.1.0
sha=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)
dirty=""; git diff --quiet HEAD 2>/dev/null || dirty=".dirty"
if ! tag=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null); then
  echo "${first}-dev+${sha}${dirty}"
  exit 0
fi
base=${tag#v}
if [[ $(git describe --tags --exact-match --match "$tag" 2>/dev/null || true) == "$tag" && -z $dirty ]]; then
  echo "$base"
else
  IFS=. read -r major minor patch <<<"$base"
  echo "${major}.${minor}.$((patch + 1))-dev+${sha}${dirty}"
fi
