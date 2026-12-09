#!/usr/bin/env bash
# Runs one stage of a measurement job and appends its name, exit, wall time in
# seconds and peak memory in KiB to OUT/stages.tsv. The peak is the job
# cgroup's memory.peak where the kernel offers it (a runner's whole job, so
# the largest stage so far), else the stage's own process-tree peak that
# tools/measure exec samples from /proc.
# usage: stage.sh OUT NAME COMMAND...
set -euo pipefail
[ $# -ge 3 ] || {
  echo "usage: stage.sh OUT NAME COMMAND..." >&2
  exit 2
}
out=$1 name=$2
shift 2
mkdir -p "$out/.stage"
cgroup="/sys/fs/cgroup$(cut -d: -f3 /proc/self/cgroup | head -1)"
start=$(date +%s.%N)
rc=0
if [ -r "$cgroup/memory.peak" ]; then
  "$@" || rc=$?
  peak=$(($(cat "$cgroup/memory.peak") / 1024))
else
  here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
  (cd "$here/../.." && go build -o "$out/.stage/measure" ./tools/measure)
  "$out/.stage/measure" exec --dir "$out/.stage" --side "$name" -- "$@" || rc=$?
  [ "$(cat "$out/.stage/$name.exit" 2>/dev/null)" != timeout ] || rc=124
  peak=$(cat "$out/.stage/$name.rss" 2>/dev/null || echo unknown)
fi
end=$(date +%s.%N)
[ -f "$out/stages.tsv" ] || printf 'stage\texit\tseconds\tpeak_kib\n' >"$out/stages.tsv"
printf '%s\t%s\t%.1f\t%s\n' "$name" "$rc" "$(echo "$end - $start" | awk '{print $1 - $3}')" "$peak" >>"$out/stages.tsv"
exit "$rc"
