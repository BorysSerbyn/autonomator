#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
die() { echo "in-container.sh: $*" >&2; exit 2; }

engine=${CONTAINER:-$(command -v docker || command -v podman || true)}
[ -n "$engine" ] || die "install Docker or Podman, or name one with CONTAINER="
"$engine" info >/dev/null 2>&1 || die "$engine isn't running"

go_version=$(sed -n 's/^go //p' "$root/core/go.mod")
image=autonomator-checks:go$go_version
"$engine" build -q -t "$image" --build-arg "GO_IMAGE=golang:$go_version-bookworm" --build-arg GOLANGCI_LINT=v2.16.0 --build-arg "USER_ID=$(id -u)" - \
  < "$root/scripts/checks.Dockerfile" >/dev/null || die "couldn't make the image $image"

git_dir=$(git -C "$root" rev-parse --path-format=absolute --git-common-dir)
args=(--rm --init --user "$(id -u):$(id -g)" -v "$root:$root" -v "$git_dir:$git_dir:ro" -v autonomator-checks:/caches -w "$root")
case $engine in *podman*) args+=(--userns keep-id --security-opt label=disable) ;; esac
[ -t 0 ] && [ -t 1 ] && args+=(-it)
read -ra more <<< "${CONTAINER_ARGS:-}"
[ $# -gt 0 ] || set -- bash
exec "$engine" run "${args[@]}" ${more[@]+"${more[@]}"} "$image" "$@"
