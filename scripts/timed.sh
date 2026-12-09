#!/usr/bin/env bash
set -uo pipefail

now() { perl -MTime::HiRes=time -e 'printf "%.1f\n", time'; }

if [[ ${1:-} == --summary ]]; then
  file=${2:?usage: timed.sh --summary <file>}
  [[ -s $file ]] || exit 0
  echo "--- timings ($file)"
  sort -t$'\t' -k1,1 -rn "$file" | awk -F'\t' '{ printf "%8.1fs  %-6s %s\n", $1, $2, $3; if ($3 !~ /^· /) total += $1 }
    END { printf "%8.1fs  sum of the steps\n", total }'
  exit 0
fi

label=${1:?usage: timed.sh <label> <command>}
cmd=${2:?usage: timed.sh <label> <command>}
start=$(now)
if [[ -n ${TIMED_HOLD:-} ]]; then
  held=$(mktemp)
  bash -c "$cmd" > "$held" 2>&1
  status=$?
  cat "$held"
  rm -f "$held"
else
  bash -c "$cmd"
  status=$?
fi
secs=$(awk -v a="$start" -v b="$(now)" 'BEGIN { printf "%.1f", b - a }')
outcome=ok
[[ $status -eq 0 ]] || outcome=failed
echo "timed: $label: ${secs}s ($outcome)"
if [[ -n ${TIMINGS:-} ]]; then
  mkdir -p "$(dirname "$TIMINGS")"
  printf '%s\t%s\t%s\n' "$secs" "$outcome" "$label" >> "$TIMINGS"
fi
exit "$status"
