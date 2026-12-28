#!/usr/bin/env bash
# Rehearses the release's npm pack: copies HEAD's JS package, sets its
# version as the release does, packs it, and requires the packed
# src/build-id.json to name exactly that version. Usage: check-pack.sh
# [version]. A pack for a host installed from a pseudo-version is made
# with BUILD_ID_DIGITS=12 npm pack, which names the 12-digit commit.
set -euo pipefail

version="${1:-9.9.9-rehearsal.1}"
root="$(git -C "$(dirname -- "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

mkdir "$work/tree"
git -C "$root" archive HEAD internal/frontends/js/npm | tar -x -C "$work/tree"
package="$work/tree/internal/frontends/js/npm"
(
  cd "$package"
  npm ci --ignore-scripts --no-audit --no-fund >/dev/null
  npm version --no-git-tag-version --allow-same-version "$version" >/dev/null
  npm pack --silent --pack-destination "$work" >"$work/packed"
)
tarball="$work/$(cat "$work/packed")"
got="$(tar -xOzf "$tarball" package/src/build-id.json)"
want="{\"build\":\"$version\"}"
if [ "$got" != "$want" ]; then
  printf 'check-pack: the packed src/build-id.json holds %s, want %s\n' "$got" "$want" >&2
  exit 1
fi
printf 'check-pack: %s packs build %s\n' "$(basename -- "$tarball")" "$version"
