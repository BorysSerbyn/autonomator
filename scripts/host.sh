#!/usr/bin/env bash
host_layer="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/host/$(uname -s | tr '[:upper:]' '[:lower:]').sh"
[ -f "$host_layer" ] || { echo "$(basename "$0"): no host layer for $(uname -s): developing is supported on macOS and Linux (scripts/host/)" >&2; exit 1; }
# shellcheck source=/dev/null
. "$host_layer"
