#!/usr/bin/env bash
# Checks that every file moves.tsv copies is byte-identical to its source blob,
# with the source's mode and not ignored by git, unless transforms.tsv lists the
# destination, and that no file under a copied directory lacks a source row or a
# transforms.tsv "add" row. Source commits are sources.tsv's; deadset rows read this repository's own
# objects, the others the scratch clones under SRC (default ../_src beside the
# worktree).
#
# Usage: tools/import/verify.sh
set -euo pipefail

cd -- "$(git rev-parse --show-toplevel)"
dir=tools/import
src_root=${SRC:-$(cd .. && pwd)/_src}
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

clone_of() {
  if [ "$1" = deadset ]; then
    pwd
  else
    printf '%s/%s\n' "$src_root" "$1"
  fi
}

# expected: destination path, mode, blob id; one line per source file.
while IFS=$'\t' read -r repo sha; do
  case "$repo" in '#'* | '') continue ;; esac
  printf '%s\t%s\n' "$repo" "$sha"
done <"$dir/sources.tsv" >"$work/sources"

while IFS=$'\t' read -r repo src dst; do
  case "$repo" in '#'* | '') continue ;; esac
  sha=$(awk -F'\t' -v r="$repo" '$1 == r { print $2 }' "$work/sources")
  [ -n "$sha" ] || {
    printf 'verify.sh: moves.tsv names %s, which sources.tsv does not\n' "$repo" >&2
    exit 1
  }
  git -C "$(clone_of "$repo")" -c core.quotePath=false ls-tree -r --full-tree "$sha" -- "$src" >"$work/tree"
  [ -s "$work/tree" ] || {
    printf 'verify.sh: %s has no %s at %s\n' "$repo" "$src" "$sha" >&2
    exit 1
  }
  while IFS=$'\t' read -r meta path; do
    read -r mode _ blob <<<"$meta"
    if [ "$path" = "$src" ]; then
      rel=$dst
    else
      rel=$dst/${path#"$src"/}
    fi
    printf '%s\t%s\t%s\n' "$rel" "$mode" "$blob"
  done <"$work/tree"
  if [ "$(git -C "$(clone_of "$repo")" cat-file -t "$sha:$src")" = tree ]; then
    printf '%s\n' "$dst" >>"$work/dirs"
  fi
done <"$dir/moves.tsv" >"$work/expected"
touch "$work/dirs"

declare -A transform
while IFS=$'\t' read -r path kind _; do
  case "$path" in '#'* | '') continue ;; esac
  transform[$path]=$kind
done <"$dir/transforms.tsv"

# The mode that lands is the index's: with core.fileMode false, git records a
# new file as 100644 whatever its permission bits, so an untracked file is
# checked by its owner execute bit.
declare -A index_mode
while IFS=$'\t' read -r meta path; do
  index_mode[$path]=${meta%% *}
done < <(git -c core.quotePath=false ls-files -s)

fail=0
: >"$work/check"
while IFS=$'\t' read -r rel mode blob; do
  kind=${transform[$rel]:-}
  if [ "$kind" = delete ]; then
    if [ -e "$rel" ]; then
      printf 'verify.sh: %s is listed as deleted but exists\n' "$rel" >&2
      fail=1
    fi
  elif [ -n "$kind" ]; then
    continue
  elif [ ! -f "$rel" ]; then
    printf 'verify.sh: %s is missing\n' "$rel" >&2
    fail=1
  else
    got=${index_mode[$rel]:-}
    if [ -z "$got" ]; then
      got=100644
      if [ $((0$(stat -c %a -- "$rel") & 0100)) -ne 0 ]; then got=100755; fi
    fi
    if [ "$got" != "$mode" ]; then
      printf 'verify.sh: %s has mode %s at its source\n' "$rel" "$mode" >&2
      fail=1
    fi
    printf '%s\t%s\n' "$rel" "$blob" >>"$work/check"
  fi
done <"$work/expected"

cut -f1 "$work/check" | git hash-object --no-filters --stdin-paths >"$work/hashes"
paste "$work/check" "$work/hashes" | awk -F'\t' '$2 != $3 { print $1 }' >"$work/differ"
while IFS= read -r rel; do
  printf 'verify.sh: %s differs from its source blob\n' "$rel" >&2
  fail=1
done <"$work/differ"

# A copied file the repository ignores is present here and absent from the
# commit, so it is checked as missing.
cut -f1 "$work/check" | git check-ignore --stdin >"$work/ignored" || true
while IFS= read -r rel; do
  printf 'verify.sh: %s is ignored by git, so the commit lacks it\n' "$rel" >&2
  fail=1
done <"$work/ignored"

{
  cut -f1 "$work/expected"
  for path in "${!transform[@]}"; do
    if [ "${transform[$path]}" = add ]; then printf '%s\n' "$path"; fi
  done
} | sort -u >"$work/known"
while IFS= read -r d; do
  git -c core.quotePath=false ls-files -co --exclude-standard -- "$d"
done <"$work/dirs" | sort -u >"$work/present"
comm -23 "$work/present" "$work/known" >"$work/unknown"
while IFS= read -r rel; do
  printf 'verify.sh: %s has no source row and no add row\n' "$rel" >&2
  fail=1
done <"$work/unknown"
exit "$fail"
