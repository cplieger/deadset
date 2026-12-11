#!/usr/bin/env bash
# Records again each deadset-ts starter row whose record under
# internal/frontends/js/npm/starters/records/ was made at other pins than
# starters/package.json, and no other row: the astro row records only with
# npm_config_before set, so recording every row fails. Exits 1 when a record
# run fails or leaves its row unrecorded.
set -euo pipefail

die() {
  printf 'record-starters.sh: %s\n' "$*" >&2
  exit 2
}

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../internal/frontends/js/npm"

# CI runs the starters on Node 26, and create-storybook refuses Node 27.
major="$(node -p 'process.versions.node.split(".")[0]')" || die "no node on PATH"
[ "$major" = 26 ] || die "the starters record on Node 26, and node is $(node --version)"

stale="$(node starters/unrecorded.ts)"
if [ -z "$stale" ]; then
  echo "Every starter row is recorded at its pins, so nothing was recorded."
  exit 0
fi
mapfile -t rows <<<"$stale"

npm ci --no-audit --no-fund
failed=()
for row in "${rows[@]}"; do
  printf 'Recording %s\n' "$row"
  DEADSET_STARTERS=record npm run test:starters -- -t "$row" || failed+=("$row")
done

left="$(node starters/unrecorded.ts)"
if [ "${#failed[@]}" -gt 0 ] || [ -n "$left" ]; then
  if [ "${#failed[@]}" -gt 0 ]; then printf 'record-starters.sh: the record run failed for %s\n' "${failed[@]}" >&2; fi
  if [ -n "$left" ]; then printf 'record-starters.sh: still unrecorded: %s\n' "$left" >&2; fi
  exit 1
fi
