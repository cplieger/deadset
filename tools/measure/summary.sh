#!/usr/bin/env bash
# Prints a measurement's figures as Markdown: each stage of OUT/stages.tsv, and
# for each side the five slowest target runs and the five largest process-tree
# peaks of OUT/<leg>/<target>/<side>.{time,rss}.
# usage: summary.sh OUT
set -euo pipefail
[ $# -eq 1 ] || {
  echo "usage: summary.sh OUT" >&2
  exit 2
}
out=$1
if [ -f "$out/stages.tsv" ]; then
  echo "| stage | exit | seconds | peak KiB |"
  echo "|---|---|---|---|"
  tail -n +2 "$out/stages.tsv" | awk -F'\t' '{printf "| %s | %s | %s | %s |\n", $1, $2, $3, $4}'
  echo
fi
for side in trio prev head; do
  runs=$(find "$out" -path "$out/.*" -prune -o -name "$side.time" -print | sort)
  [ -n "$runs" ] || continue
  for figure in time rss; do
    case $figure in
      time) echo "| $side: slowest runs (seconds) | leg/target |" ;;
      rss) echo "| $side: largest process-tree peaks (KiB) | leg/target |" ;;
    esac
    echo "|---|---|"
    while IFS= read -r f; do
      g="${f%.time}.$figure"
      [ -f "$g" ] || continue
      rel=${f#"$out"/}
      printf '%s\t%s\n' "$(cat "$g")" "${rel%/*}"
    done <<<"$runs" | sort -t$'\t' -k1,1 -g -r | awk -F'\t' 'NR <= 5 {printf "| %s | %s |\n", $1, $2}'
    echo
  done
done
