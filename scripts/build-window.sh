#!/usr/bin/env bash
set -euo pipefail
tray=$(cd "$1" && pwd) window=$(cd "$2" && pwd) out=$3
shift 3
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if [ "$window" != "$tray/windows" ]; then
  module=github.com/BorysSerbyn/autonomator/autonomator-tray
  (cd "$work" && go work init "$tray" "$tray/windows" "$window" &&
    go work edit -replace "$module@v0.0.0=$tray" -replace "$module/windows@v0.0.0=$tray/windows")
  export GOWORK="$work/go.work"
fi
cd "$window"
CGO_ENABLED=1 go build -trimpath "$@" -o "$out" .
