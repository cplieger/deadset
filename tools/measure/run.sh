#!/usr/bin/env bash
# Runs each side over target sets and settings legs into OUT/<leg>/<target>/
# <side>.{json,sarif,text,exit,time,rss,identity}. Repository targets run
# through ci-steps.sh as ci's deadset job runs them; corpus fixtures run with
# the runner's options, the fixture's configuration handed to the host as its
# central file, the only configuration file the host takes on its command line.
# usage: run.sh --sides trio,head[,prev] --targets FILE --set corpus,own,fleet
#   --legs defaults,possible,cap1 --out OUT [--prev-tag TAG] [--only ID] [--jobs N]
#   [--prepare-only true] (installs and builds the sides into OUT, runs nothing)
set -euo pipefail

die() {
  printf 'run.sh: %s\n' "$*" >&2
  exit 2
}

sides="" targets="" sets="" legs="" out="" prev_tag="" only="" jobs=4 prepare_only=false
while [ $# -gt 0 ]; do
  case "$1" in
    --sides) sides=$2 ;;
    --targets) targets=$2 ;;
    --set) sets=$2 ;;
    --legs) legs=$2 ;;
    --out) out=$2 ;;
    --prev-tag) prev_tag=$2 ;;
    --only) only=$2 ;;
    --jobs) jobs=$2 ;;
    --prepare-only) prepare_only=$2 ;;
    *) die "unknown argument $1" ;;
  esac
  shift 2
done
[ -n "$sides" ] && [ -n "$targets" ] && [ -n "$sets" ] && [ -n "$legs" ] && [ -n "$out" ] \
  || die "--sides, --targets, --set, --legs and --out are required"

here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo="$(git -C "$here" rev-parse --show-toplevel)"
candidate="$(git -C "$repo" rev-parse HEAD)"
# The head side and the rendered corpus are built from the working tree, so a
# changed or untracked file would be measured under the commit's name.
[ -z "$(git -C "$repo" status --porcelain)" ] \
  || die "the tree at $repo has uncommitted or untracked files, so its build is not $candidate"
targets="$(cd -- "$(dirname -- "$targets")" && pwd)/$(basename -- "$targets")"
mkdir -p "$out"
out="$(cd -- "$out" && pwd)"
checkouts="${MEASURE_TARGETS_DIR:-/data/deadset/wt/one-repo/_targets}"
go_dir="$(dirname -- "$(readlink -f -- "$(command -v go)")")"
node_dir="$(dirname -- "$(readlink -f -- "$(command -v node)")")"
IFS=, read -ra side_list <<<"$sides"
IFS=, read -ra set_list <<<"$sets"
IFS=, read -ra leg_list <<<"$legs"
measure="$out/.bin/measure"

# The sides are prepared once per OUT, under a lock, since the two run.sh jobs
# of one measurement share them.
prepare_sides() {
  mkdir -p "$out/.bin"
  (cd "$repo" && go build -o "$measure" ./tools/measure)
  local s
  for s in "${side_list[@]}"; do
    if [ -f "$out/$s/.ready" ] && { [ "$s" != head ] || [ "$(head -1 "$out/head/identity")" = "candidate $candidate" ]; }; then
      continue
    fi
    case "$s" in
      trio)
        rm -rf "$out/trio"
        "$here/ci-steps.sh" install-trio "$out/trio" >&2
        "$here/ci-steps.sh" identity "$out/trio" >"$out/trio/identity"
        diff -u "$here/trio-identity.txt" "$out/trio/identity" >&2 \
          || die "the installed trio is not the one tools/measure/trio-identity.txt names"
        ;;
      head)
        rm -rf "$out/head"
        mkdir -p "$out/head/bin"
        (cd "$repo" && go build -o "$out/head/bin/deadset" ./cmd/deadset)
        pack_js "$repo/internal/frontends/js/npm" "$out/head"
        { echo "candidate $candidate" && "$here/ci-steps.sh" identity --unpublished "$out/head"; } >"$out/head/identity"
        ;;
      prev)
        [ -n "$prev_tag" ] || die "the prev side needs --prev-tag"
        rm -rf "$out/prev"
        (cd "$repo" && "$measure" pair --rebuild "$prev_tag" --manifest "$here/pairs/$prev_tag.json" --dir "$out/prev")
        npm install --global --prefix "$out/prev/js" --ignore-scripts --no-audit --no-fund "$out/prev/deadset-ts.tgz" >&2
        { echo "tag $prev_tag" && "$here/ci-steps.sh" identity --unpublished "$out/prev"; } >"$out/prev/identity"
        ;;
      *) die "unknown side $s" ;;
    esac
    touch "$out/$s/.ready"
  done
}

# Packs the JS package and installs the tarball as ci installs a package.
pack_js() {
  local pkg=$1 dest=$2 name
  (cd "$pkg" && npm ci --ignore-scripts --no-audit --no-fund >&2 \
    && npm pack --silent --pack-destination "$dest" >"$dest/.packed")
  name="$(cat "$dest/.packed")"
  rm "$dest/.packed"
  mv "$dest/$name" "$dest/deadset-ts.tgz"
  npm install --global --prefix "$dest/js" --ignore-scripts --no-audit --no-fund "$dest/deadset-ts.tgz" >&2
}

# Checks out one repository target at its sha as a git checkout of its own, so
# git ls-files answers as on a runner; an existing clean checkout is reused.
# A target whose local clone is absent (on a runner) is cloned from its url.
checkout() {
  local src=$1 url=$2 sha=$3 dir=$4
  if [ -d "$dir/.git" ] && [ "$(git -C "$dir" rev-parse HEAD)" = "$sha" ] \
    && [ -z "$(git -C "$dir" status --porcelain --untracked-files=no)" ]; then
    return 0
  fi
  rm -rf "$dir"
  if [ -e "$src/.git" ]; then
    git clone -q --shared --no-checkout "$src" "$dir"
  else
    git clone -q --no-checkout "$url" "$dir"
  fi
  if ! git -C "$dir" cat-file -e "$sha^{commit}" 2>/dev/null; then
    git -C "$dir" fetch -q --no-tags "$url" "$sha"
  fi
  git -C "$dir" -c advice.detachedHead=false checkout -q --detach "$sha"
}

# The nested targets of a checkout, as ci's detect step builds deadset_targets:
# with a root go.mod, every tracked <dir>/go.mod outside node_modules, vendor,
# testdata, static and dist whose dir holds a tracked .go file.
nested_of() {
  local dir=$1 f d
  [ -f "$dir/go.mod" ] || return 0
  while IFS= read -r f; do
    [ -z "$f" ] && continue
    d=$(dirname -- "$f")
    if [ -z "$(git -C "$dir" ls-files -- "$d/*.go" | head -1)" ]; then continue; fi
    printf '%s\n' "$d"
  done < <(git -C "$dir" ls-files '*/go.mod' | grep -Ev '(^|/)(node_modules|vendor|testdata|static|dist)/' || true)
}

side_dir() {
  case "$1" in
    trio | head | prev) printf '%s\n' "$out/$1" ;;
    *) die "unknown side $1" ;;
  esac
}

# How a side is invoked: the trio writes a run directory, the head the report
# on stdout, and prev as its pair manifest records.
side_form() {
  case "$1" in
    trio) echo run-dir ;;
    head) echo stdout ;;
    prev) jq -r .invocation "$here/pairs/$prev_tag.json" ;;
    *) die "unknown side $1" ;;
  esac
}

# The jq path of each leg's key, and the value it sets.
leg_path() {
  case "$1" in
    possible) echo '.analysis.min_confidence' ;;
    cap1) echo '.reporters.max_findings' ;;
    *) echo "" ;;
  esac
}
leg_value() {
  case "$1" in
    possible) echo '"possible"' ;;
    cap1) echo 1 ;;
    *) echo "" ;;
  esac
}

# Moves what ci-steps.sh analyze wrote for one side into the layout's names.
flatten() {
  local dir=$1 s=$2 d="$1/$2.d"
  [ -f "$d/report.json" ] && mv "$d/report.json" "$dir/$s.json"
  [ -f "$d/report.sarif" ] && mv "$d/report.sarif" "$dir/$s.sarif"
  [ -f "$d/text" ] && mv "$d/text" "$dir/$s.text"
  [ -f "$d/step.exit" ] && mv "$d/step.exit" "$dir/$s.step.exit"
  if [ ! -f "$dir/$s.exit" ]; then
    if [ -f "$d/exit" ]; then mv "$d/exit" "$dir/$s.exit"; else echo none >"$dir/$s.exit"; fi
  fi
  return 0
}

# Records one side's identity for one target: the candidate, the target sha,
# the central and repository config sha256s, the effective leg value, and the
# side's executables.
identity() {
  local dir=$1 s=$2 target_sha=$3 central=$4 config=$5 effective=$6
  {
    echo "candidate $candidate"
    echo "target $target_sha"
    echo "central $(sha256sum <"$central" | cut -d' ' -f1)"
    if [ -f "$config" ]; then echo "config $(sha256sum <"$config" | cut -d' ' -f1)"; else echo "config none"; fi
    echo "leg $effective"
    for f in "$(side_dir "$s")"/bin/* "$(side_dir "$s")"/deadset-ts.tgz; do
      [ -f "$f" ] && echo "sha256 $(basename -- "$f") $(sha256sum <"$f" | cut -d' ' -f1)"
    done
    cat "$(side_dir "$s")/identity"
  } >"$dir/$s.identity"
}

# Runs every side of one leg on one repository target.
run_repo_leg() {
  local id=$1 root=$2 target=$3 sha=$4 leg=$5 dir s config key value backup="" effective
  dir="$out/$leg/$id"
  mkdir -p "$dir"
  # Where the oracle and the metamorphic checks find the analyzed tree: the
  # tree to copy, the target's path in it, and how the target runs.
  printf '%s\n%s\nrepo\n' "$root" "$target" >"$dir/target"
  config="$root/$target/deadset.json"
  key="$(leg_path "$leg")"
  value="$(leg_value "$leg")"
  if [ -n "$key" ] && [ -f "$config" ] && jq -e "$key != null" "$config" >/dev/null; then
    backup="$(mktemp)"
    cp "$config" "$backup"
    jq "$key = $value" "$backup" >"$config"
    cp "$config" "$dir/overlay.json"
  fi
  for s in "${side_list[@]}"; do
    rm -rf "${dir:?}/$s".*
    "$measure" exec --dir "$dir" --side "$s" -- \
      "$here/ci-steps.sh" analyze --side "$(side_dir "$s")" --form "$(side_form "$s")" --root "$root" --target "$target" --leg "$leg" --out "$dir/$s.d" \
      >"$dir/$s.log" 2>&1 || true
    flatten "$dir" "$s"
    # The census's or the analysis's setup or run failure class, which a
    # repository target is compared by as a corpus fixture is.
    { grep -oE '^(setup|run) failure: [a-z0-9-]+' "$dir/$s.log" || echo none; } | head -1 >"$dir/$s.class"
    effective=default
    if [ -n "$key" ]; then
      effective="$(jq -c "$key" "$dir/$s.d/print-config.json" 2>/dev/null || echo unread)"
      if [ "$(cat "$dir/$s.exit")" != no-program ] && [ "$effective" != "$value" ]; then
        [ -n "$backup" ] && cp "$backup" "$config"
        die "$leg $id: side $s ran with ${key#.} $effective, not $value"
      fi
    fi
    identity "$dir" "$s" "$sha" "$dir/$s.d/central.json" "$config" "$effective"
  done
  if [ -n "$backup" ]; then
    cp "$backup" "$config"
    rm "$backup"
  fi
}

# Runs one side of one leg on one rendered corpus fixture.
run_corpus_one() {
  local id=$1 fixture_dir=$2 language=$3 leg=$4 s=$5 digest=$6 dir central run rc opts=()
  dir="$out/$leg/$id"
  mkdir -p "$dir"
  printf '%s\n%s\ncorpus\n' "$fixture_dir" "$(sed -n 's/^--target=//p' "$fixture_dir/options")" >"$dir/target"
  rm -rf "${dir:?}/$s".*
  central="$dir/$s.central.json"
  cp "$fixture_dir/deadset.json" "$central"
  case "$leg" in
    possible) jq '.analysis = ((.analysis // {}) + {min_confidence: "possible"})' "$fixture_dir/deadset.json" >"$central" ;;
    cap1) jq '.reporters = ((.reporters // {}) + {max_findings: 1})' "$fixture_dir/deadset.json" >"$central" ;;
  esac
  while IFS= read -r opt; do
    case "$opt" in
      --config=*) opts+=("--central=$central") ;;
      *) opts+=("$opt") ;;
    esac
  done <"$fixture_dir/options"
  run="$(mktemp -d)"
  rc=0
  if [ "$(side_form "$s")" = stdout ]; then
    # The report on stdout, then the command ci runs, whose text, SARIF and
    # exit are the side's.
    (cd "$fixture_dir" \
      && PATH="$(side_dir "$s")/bin:$(side_dir "$s")/js/bin:$go_dir:$node_dir:/usr/bin:/bin" GOOS=linux GOARCH=amd64 \
        deadset analyze "${opts[@]}" "--languages=$language" --formats=json --exit-code=on \
        >"$run/report.json" 2>"$dir/$s.json.log") || true
    (cd "$fixture_dir" \
      && PATH="$(side_dir "$s")/bin:$(side_dir "$s")/js/bin:$go_dir:$node_dir:/usr/bin:/bin" GOOS=linux GOARCH=amd64 \
        "$measure" exec --dir "$dir" --side "$s" -- \
        deadset analyze "${opts[@]}" "--languages=$language" --formats=text,sarif "--sarif=$run/report.sarif" --exit-code=on \
        >"$dir/$s.text" 2>"$dir/$s.log") || rc=$?
    [ -s "$run/report.json" ] && cp "$run/report.json" "$dir/$s.json"
    [ -f "$run/report.sarif" ] && cp "$run/report.sarif" "$dir/$s.sarif"
  else
    (cd "$fixture_dir" \
      && PATH="$(side_dir "$s")/bin:$(side_dir "$s")/js/bin:$go_dir:$node_dir:/usr/bin:/bin" GOOS=linux GOARCH=amd64 \
        "$measure" exec --dir "$dir" --side "$s" -- \
        deadset analyze "${opts[@]}" "--languages=$language" "--run-dir=$run/run" --formats=text,sarif --exit-code=on \
        >"$dir/$s.text" 2>"$dir/$s.log") || rc=$?
    [ -f "$run/run/report.json" ] && cp "$run/run/report.json" "$dir/$s.json"
    [ -f "$run/run/report.json.sarif" ] && cp "$run/run/report.json.sarif" "$dir/$s.sarif"
  fi
  [ -f "$dir/$s.exit" ] || echo "$rc" >"$dir/$s.exit"
  # Each analyzer's own report is what the corpus runner answers a fixture
  # with, and the only report a run refused after the analyzers ran leaves.
  for f in "$run"/run/report.deadset-*.json; do
    [ -f "$f" ] || continue
    f=${f##*/report.}
    cp "$run/run/report.$f" "$dir/$s.analyzer.${f%.json}.json"
  done
  # The class is the run's setup or run failure class, else its first
  # diagnostic other than the run directory's, which names each run afresh.
  { grep -oE '^(setup|run) failure: [a-z0-9-]+' "$dir/$s.log" \
    || grep -v '^deadset: the run directory is ' "$dir/$s.log" || echo none; } | head -1 >"$dir/$s.class"
  rm -rf "$run"
  identity "$dir" "$s" "$digest" "$central" none "$leg $(jq -c '[.analysis.min_confidence, .reporters.max_findings]' "$central")"
}
export -f run_corpus_one side_dir side_form identity die
export out candidate measure go_dir node_dir here prev_tag

run_corpus() {
  local fixture language digest leg s
  if [ "$(cat "$out/targets/corpus/.candidate" 2>/dev/null)" != "$candidate" ]; then
    rm -rf "$out/targets/corpus"
    (cd "$repo" && "$measure" render-corpus --out "$out/targets/corpus")
    echo "$candidate" >"$out/targets/corpus/.candidate"
  fi
  while IFS=$'\t' read -r fixture language digest; do
    if [ -n "$only" ] && [ "corpus/$fixture/$language" != "$only" ]; then continue; fi
    echo "corpus/$fixture/$language" >>"$out/runs/corpus.targets"
    for leg in "${leg_list[@]}"; do
      for s in "${side_list[@]}"; do
        printf '%s\0%s\0%s\0%s\0%s\0%s\0' "corpus/$fixture/$language" "$out/targets/corpus/$fixture/$language" "$language" "$leg" "$s" "$digest"
      done
    done
  done <"$out/targets/corpus/manifest.tsv" \
    | xargs -0 -n 6 -P "$jobs" bash -c 'run_corpus_one "$@"' _
}

run_repos() {
  local set=$1 n i name src url sha dir nested listed t id leg
  n="$(jq --arg s "$set" '.[$s] | length' "$targets")"
  for ((i = 0; i < n; i++)); do
    name="$(jq -r --arg s "$set" --argjson i "$i" '.[$s][$i].name' "$targets")"
    src="$(jq -r --arg s "$set" --argjson i "$i" '.[$s][$i].source' "$targets")"
    url="$(jq -r --arg s "$set" --argjson i "$i" '.[$s][$i].url // ""' "$targets")"
    sha="$(jq -r --arg s "$set" --argjson i "$i" '.[$s][$i].sha' "$targets")"
    if [ "$sha" = head ]; then
      sha=$candidate
      src=$repo
    fi
    dir="$checkouts/$name-${sha:0:12}"
    checkout "$src" "$url" "$sha" "$dir"
    nested="$(nested_of "$dir")"
    listed="$(jq -r --arg s "$set" --argjson i "$i" '.[$s][$i].nested[]?' "$targets")"
    [ "$nested" = "$listed" ] || die "$set/$name: the nested targets at $sha are not the ones $targets lists"
    for t in . $nested; do
      id="$set/$name"
      if [ "$t" != . ]; then id="$set/$name@${t//\//:}"; fi
      if [ -n "$only" ] && [ "$id" != "$only" ]; then continue; fi
      echo "$id" >>"$out/runs/$set.targets"
      for leg in "${leg_list[@]}"; do
        run_repo_leg "$id" "$dir" "$t" "$sha" "$leg"
      done
    done
  done
}

mkdir -p "$out/runs"
exec 9>"$out/.prepare.lock"
flock 9
prepare_sides
flock -u 9
[ "$prepare_only" = true ] && exit 0
for set in "${set_list[@]}"; do
  : >"$out/runs/$set.targets"
  case "$set" in
    corpus) run_corpus ;;
    own | fleet) run_repos "$set" ;;
    *) die "unknown set $set" ;;
  esac
  jq -n --arg set "$set" --arg candidate "$candidate" --arg sides "$sides" --arg legs "$legs" \
    --rawfile targets "$out/runs/$set.targets" \
    '{set: $set, candidate: $candidate, sides: ($sides | split(",")), legs: ($legs | split(",")),
      targets: ($targets | split("\n") | map(select(. != "")))}' >"$out/runs/$set.json"
done
