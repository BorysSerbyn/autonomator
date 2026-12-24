#!/usr/bin/env bash
set -euo pipefail
test=${1:?usage: perf.sh cost|reads}
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
die() { echo "perf.sh: $*" >&2; exit 2; }

engine=${CONTAINER:-$(command -v docker || command -v podman || true)}
[ -n "$engine" ] || die "it runs in a container: install Docker or Podman (on a Mac, OrbStack, Docker Desktop or Colima), or name one with CONTAINER="
"$engine" info >/dev/null 2>&1 || die "$engine isn't running"

working_tree() {
  local index
  index=$(mktemp)
  GIT_INDEX_FILE=$index git read-tree HEAD
  GIT_INDEX_FILE=$index git add -A core tools/perf
  GIT_INDEX_FILE=$index git write-tree
  rm -f "$index"
}
named() {
  local short
  short=$(git rev-parse --short "$1^{commit}")
  case $short in "$1"*) echo "$short" ;; *) echo "$1 ($short)" ;; esac
}
here=$(working_tree)
candidate=${CANDIDATE:-$here}
git rev-parse --verify -q "$candidate^{tree}" >/dev/null || die "CANDIDATE $candidate isn't a commit here"
if [ -n "${CANDIDATE:-}" ]; then compared=$(named "$candidate"); else compared="this checkout"; fi
if [ -n "${BASE:-}" ]; then
  base=$BASE
  git rev-parse --verify -q "$base^{commit}" >/dev/null || die "BASE $base isn't a commit here"
  compared="$compared against $(named "$base")"
else
  base=$(git merge-base origin/main "${CANDIDATE:-HEAD}") || die "no merge base with origin/main: name one with BASE="
  compared="$compared against $(git rev-parse --short "$base"), where it left origin/main"
fi
echo "$test: $compared"

go_version=$(sed -n 's/^go //p' tools/perf/go.mod)
mkdir -p build/perf
timeline=build/perf/$test-$(date +%Y%m%d-%H%M%S).txt
scratch=$(mktemp -d)
trap '[ ! -s "$scratch/container" ] || "$engine" rm -f "$(cat "$scratch/container")" >/dev/null; rm -rf "$scratch"' EXIT
measured=0
# shellcheck disable=SC2016
{
  git archive --prefix=base/ "$base" core
  git archive --prefix=candidate/ "$candidate" core
  git archive --prefix=harness/ "$here" tools/perf
} | "$engine" run --cidfile "$scratch/container" -i --init \
  -v autonomator-perf-gomod:/go/pkg/mod -v autonomator-perf-gocache:/root/.cache/go-build -e GOTOOLCHAIN=auto \
  "golang:$go_version-bookworm" bash -c '
    set -e
    mkdir -p /perf/src /perf/bin /perf/homes && cd /perf/src && tar -x --ignore-zeros
    echo "Building both builds and the harness"
    for b in base candidate; do (cd "$b/core" && go build -o "/perf/bin/$b" ./cmd/autono 2>/perf/build.log) || { cat /perf/build.log; exit 2; }; done
    (cd harness/tools/perf && go build -o /perf/bin/perf .)
    exec /perf/bin/perf "$1" /perf/homes /perf/timeline /perf/bin/base /perf/bin/candidate' perf "$test" || measured=$?
[ $measured -le 1 ] || exit $measured
"$engine" cp "$(cat "$scratch/container"):/perf/timeline" "$scratch/timeline"
{ echo "$test: $compared"; echo; cat "$scratch/timeline"; } >"$timeline"
echo "What each daemon used over time: $timeline"
exit $measured
