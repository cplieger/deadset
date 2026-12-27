#!/usr/bin/env bash
# The step bodies read ci's step env and source ci's gha-log.sh through
# CI_TOOLS, and read_outputs assigns out_* with printf -v.
# shellcheck disable=SC1091,SC2030,SC2031,SC2153,SC2154
# Runs cplieger/ci's deadset job steps here, so the measurement harness installs
# and runs each side as ci does. Each body between a "ci-step:" marker and its
# end marker is that step's `run:` block in testdata/deadset-ci.yaml (cplieger/ci
# a51f4b0), changed only by the line substitutions in testdata/ci-steps.subst;
# cisteps_test.go fails on any other difference.
set -euo pipefail

# The pins of deadset-ci.yaml's env block; cisteps_test.go checks them.
DEADSET_VERSION=v2.0.0-dev.59
DEADSET_GO_VERSION=v2.0.0-dev.70
DEADSET_TS_VERSION=8.0.0-dev.34
export DEADSET_VERSION DEADSET_GO_VERSION DEADSET_TS_VERSION

here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
CI_TOOLS="$here/testdata"
TRIO_DIR="${TRIO_DIR:-/data/deadset/wt/one-repo/_trio}"
go_dir="$(dirname -- "$(readlink -f -- "$(command -v go)")")"
node_dir="$(dirname -- "$(readlink -f -- "$(command -v node)")")"
export CI_TOOLS
unset GOFLAGS

die() {
  printf 'ci-steps.sh: %s\n' "$*" >&2
  exit 2
}

step_resolve_target() (
  # ci-step: Resolve target
  set -euo pipefail
  work="$(mktemp -d "$RUNNER_TEMP/deadset.XXXXXX")"
  kind=library
  if [ -f Dockerfile ]; then kind=application; fi
  central_languages='[]'
  if [ "$TARGET" != . ]; then central_languages='["go"]'; fi
  jq -n --arg kind "$kind" --argjson languages "$central_languages" \
    '{target: {kind: $kind}} + if $languages == [] then {} else {analysis: {languages: $languages}} end' \
    >"$work/central.json"
  prefix=""
  if [ "$TARGET" != . ]; then prefix="$TARGET/"; fi
  go_mod=false
  go_sum=""
  if [ -f go.mod ]; then
    go_mod=true
    if [ -f go.sum ]; then go_sum="${prefix}go.sum"; fi
  fi
  {
    echo "work=$work"
    echo "go_mod=$go_mod"
    echo "go_sum=$go_sum"
  } >>"$GITHUB_OUTPUT"
  # ci-step-end
)

step_install_deadset() (
  # ci-step: Install deadset
  set -euo pipefail
  . "$CI_TOOLS/gha-log.sh"
  retry() {
    local attempt=1 max=4 delay=5
    until "$@"; do
      if [ "$attempt" -ge "$max" ]; then
        gha_annotate error '%s failed after %s attempts' "$*" "${max}"
        return 1
      fi
      gha_annotate warning '%s attempt %s/%s failed, so it is retried in %ss' "$*" "${attempt}" "${max}" "${delay}"
      sleep "${RETRY_SLEEP:-$delay}"
      attempt=$((attempt + 1))
      delay=$((delay * 2))
    done
  }
  install_pinned() {
    local scratch
    scratch="$(mktemp -d "$RUNNER_TEMP/install.XXXXXX")"
    (cd "$scratch" && go mod init install && retry go get "$1@$2" && go install "$1")
  }
  export GOTOOLCHAIN=auto GOBIN="$RUNNER_TEMP/bin"
  {
    echo "GOTOOLCHAIN=auto"
    echo "GOBIN=$GOBIN"
  } >>"$GITHUB_ENV"
  echo "$GOBIN" >>"$GITHUB_PATH"
  install_pinned github.com/cplieger/deadset/v2/cmd/deadset "$DEADSET_VERSION"
  # ci-step-end
)

step_census() (
  # ci-step: Languages in scope (deadset)
  set -euo pipefail
  . "$CI_TOOLS/gha-log.sh"
  rc=0
  deadset print-languages --target=. --central="$WORK/central.json" \
    >"$WORK/census.json" 2>"$WORK/census.err" || rc=$?
  cat "$WORK/census.err" >&2
  if [ "$rc" -eq 3 ] && grep -q '^setup failure: no-program: ' "$WORK/census.err"; then
    gha_annotate notice 'deadset finds no program at %s, so there is nothing to check.' "$TARGET"
    echo "analyze=false" >>"$GITHUB_OUTPUT"
    exit 0
  fi
  if [ "$rc" -ne 0 ]; then
    gha_annotate error 'deadset print-languages exited %s, so the languages in scope at %s are unknown and nothing was checked. Its error is above.' "$rc" "$TARGET"
    exit 1
  fi
  if ! jq -e '(.languages | type == "array" and length > 0) and (.analyzers | type == "array")' \
    "$WORK/census.json" >/dev/null 2>&1; then
    echo "::error::deadset print-languages wrote no census naming the languages in scope and their analyzers, so nothing was checked."
    exit 1
  fi
  analyzers="$(jq -r '.analyzers | map(.name) | join(",")' "$WORK/census.json")"
  from() {
    jq -r --arg language "$1" '.languages[] | select(.language == $language) | .provenance' "$WORK/census.json"
  }
  ran="analyzers $analyzers"
  if [ -z "$analyzers" ]; then ran="no analyzer: deadset reads these languages itself"; fi
  echo "analysis.languages $(jq -r '[.languages[] | "\(.language) (\(.provenance))"] | join(", ")' "$WORK/census.json"); $ran"
  go=false
  ts=false
  IFS=, read -ra names <<<"$analyzers"
  for name in "${names[@]}"; do
    case "$name" in
      deadset-go) go=true ;;
      deadset-ts) ts=true ;;
      *)
        gha_annotate error 'deadset would run the analyzer %s at %s, and this check installs only deadset-go and deadset-ts. Leave providers.analyzers out of deadset.json.' "$name" "$TARGET"
        exit 1
        ;;
    esac
  done
  # With no go.mod at the target, deadset-go analyzes every module below
  # it in one report, skipping the directories its `./...` skips.
  go_dirs=()
  if [ "$go" = true ] && [ -f go.mod ]; then
    go_dirs=(.)
  elif [ "$go" = true ]; then
    while IFS= read -r file; do
      case "/$file" in
        */node_modules/* | */testdata/* | */vendor/* | */.*/* | */_*/*) continue ;;
      esac
      go_dirs+=("$(dirname -- "$file")")
    done < <(git ls-files -- ':(glob)**/go.mod')
  fi
  # JavaScript with no package.json, such as a node script, has nothing
  # to install.
  npm_dirs=()
  manifests=0
  while IFS= read -r file; do
    case "/$file" in
      */node_modules/* | */testdata/* | */vendor/* | */.*/*) continue ;;
      */package.json) manifests=$((manifests + 1)) ;;
      *) if [ "$ts" = true ]; then npm_dirs+=("$(dirname -- "$file")"); fi ;;
    esac
  done < <(git ls-files -- ':(glob)**/package-lock.json' ':(glob)**/package.json')
  if [ "$ts" = true ] && [ "$manifests" -gt 0 ] && [ "${#npm_dirs[@]}" -eq 0 ]; then
    gha_annotate error 'TypeScript is in scope at %s (%s), but no package-lock.json is tracked under it, so its dependencies cannot be installed for deadset-ts. Commit the lockfile, or add a root deadset.json whose analysis.languages leaves ts out.' "$TARGET" "$(from ts)"
    exit 1
  fi
  prefix=""
  if [ "$TARGET" != . ]; then prefix="$TARGET/"; fi
  {
    echo "analyze=true"
    echo "go=$go"
    echo "ts=$ts"
    echo "go_dirs<<GO_DIRS_END"
    for d in "${go_dirs[@]}"; do printf '%s\n' "$d"; done
    echo "GO_DIRS_END"
    echo "npm_dirs<<NPM_DIRS_END"
    for d in "${npm_dirs[@]}"; do printf '%s\n' "$d"; done
    echo "NPM_DIRS_END"
    echo "lockfiles<<LOCKFILES_END"
    for d in "${npm_dirs[@]}"; do
      if [ "$d" = . ]; then
        printf '%spackage-lock.json\n' "$prefix"
      else
        printf '%s%s/package-lock.json\n' "$prefix" "$d"
      fi
    done
    echo "LOCKFILES_END"
  } >>"$GITHUB_OUTPUT"
  # ci-step-end
)

step_install_deps() (
  # ci-step: Install analyzers and dependencies
  set -euo pipefail
  . "$CI_TOOLS/gha-log.sh"
  # Install deadset's retry and install_pinned, for the same proxy faults.
  retry() {
    local attempt=1 max=4 delay=5
    until "$@"; do
      if [ "$attempt" -ge "$max" ]; then
        gha_annotate error '%s failed after %s attempts' "$*" "${max}"
        return 1
      fi
      gha_annotate warning '%s attempt %s/%s failed, so it is retried in %ss' "$*" "${attempt}" "${max}" "${delay}"
      sleep "${RETRY_SLEEP:-$delay}"
      attempt=$((attempt + 1))
      delay=$((delay * 2))
    done
  }
  install_pinned() {
    local scratch
    scratch="$(mktemp -d "$RUNNER_TEMP/install.XXXXXX")"
    (cd "$scratch" && go mod init install && retry go get "$1@$2" && go install "$1")
  }
  if [ "$GO" = true ]; then
    install_analyzer deadset-go
    while IFS= read -r dir; do
      if [ -z "$dir" ]; then continue; fi
      (cd "$dir" && retry go mod download)
    done < <(printf '%s\n' "$GO_DIRS")
  fi
  if [ "$TS" = true ]; then
    install_analyzer deadset-ts
  fi
  while IFS= read -r dir; do
    if [ -z "$dir" ]; then continue; fi
    gha_say 'npm ci in %s' "$dir"
    (cd "$dir" && npm ci --ignore-scripts --no-audit --no-fund)
  done < <(printf '%s\n' "$NPM_DIRS")
  # ci-step-end
)

step_dead_code() (
  # ci-step: Dead code (deadset)
  set -euo pipefail
  . "$CI_TOOLS/gha-log.sh"
  misplaced=0
  while IFS= read -r dir; do
    if [ -z "$dir" ] || [ "$dir" = . ]; then continue; fi
    for name in deadset.json deadset-ignore.json deadset-baseline.json deadset-edges.json; do
      if [ -n "$(git ls-files -- "$dir/$name")" ]; then
        rel="$dir/$name"
        if [ "$TARGET" != . ]; then rel="$TARGET/$rel"; fi
        gha_annotate error -p file="$rel" '%s is never read: deadset reads %s at the target root, %s, only. Move it there and make its paths relative to that root.' "$rel" "$name" "$TARGET"
        misplaced=1
      fi
    done
  done < <(printf '%s\n' "$NPM_DIRS")
  deadset print-config --target=. --central="$WORK/central.json" \
    | jq -r '"target.kind \(.target.kind) (\(.provenance["target.kind"]))"' \
    || true
  rc=0
  deadset analyze --target=. --central="$WORK/central.json" --run-dir="$WORK/run" \
    --formats=text,sarif --exit-code="$EXIT_CODE" || rc=$?
  if { [ "$rc" -eq 0 ] || [ "$rc" -eq 1 ]; } && [ ! -s "$WORK/run/report.json.sarif" ]; then
    gha_annotate error 'deadset exited %s but wrote no SARIF report to %s/run/report.json.sarif, though --formats=text,sarif asked for one, so its findings cannot reach code scanning.' "$rc" "$WORK"
    exit 1
  fi
  printf '%s\n' "$rc" >"$WORK/analyze.exit"
  case "$rc" in
    0) ;;
    1)
      echo "::error::deadset reported dead code, listed above. Delete it, wire it up, or adjudicate it with a deadset:ignore directive that names the code and the reason."
      exit 1
      ;;
    2)
      echo "::error::deadset refused the run (exit 2), so nothing was checked. The usage or configuration error is above."
      exit 1
      ;;
    3)
      echo "::error::deadset produced no answer (exit 3), so nothing was checked. The class line above names the cause: a setup failure is fixed in the repository, a run failure in the install or the tools."
      exit 1
      ;;
    4)
      echo "::error::deadset left a cross-language finding pending (exit 4): a deadset-edges.json edge names a side no analyzer in this run reported, so the finding was neither confirmed nor cleared. Check that analysis.languages holds every language the edge spans."
      exit 1
      ;;
    127)
      echo "::error::deadset is not on PATH, so nothing was checked. Check the Install deadset step above, which installs the pinned build."
      exit 1
      ;;
    *)
      gha_annotate error 'deadset exited %s, which is no verdict, so nothing was checked.' "$rc"
      exit 1
      ;;
  esac
  if [ "$misplaced" -ne 0 ]; then exit 1; fi
  # ci-step-end
)

# Installs the pinned analyzer during install-trio; during analyze it only checks
# that the side holds it, so a side never runs another side's analyzer.
install_analyzer() {
  case "$INSTALL_MODE:$1" in
    install:deadset-go) install_pinned github.com/cplieger/deadset-go/v2/cmd/deadset-go "$DEADSET_GO_VERSION" ;;
    install:deadset-ts) npm install --global --ignore-scripts --no-audit --no-fund "$TRIO_TS_TARBALL" ;;
    check:*) command -v "$1" >/dev/null || die "the side has no $1 on PATH" ;;
    check-host:deadset-go) ;;
    check-host:deadset-ts) command -v "$1" >/dev/null || die "the side has no $1 on PATH" ;;
    *) die "unknown analyzer $1" ;;
  esac
}
# Reads a GITHUB_OUTPUT file into out_<key> variables, both of its forms.
read_outputs() {
  local line key delim value
  while IFS= read -r line; do
    if [[ $line != *=* && $line == *'<<'* ]]; then
      key=${line%%<<*}
      delim=${line#*<<}
      value=""
      while IFS= read -r line && [ "$line" != "$delim" ]; do value+="$line"$'\n'; done
      value=${value%$'\n'}
    else
      key=${line%%=*}
      value=${line#*=}
    fi
    printf -v "out_$key" '%s' "$value"
  done <"$1"
}

# Applies the GITHUB_ENV and GITHUB_PATH files a step wrote.
apply_env() {
  local line
  while IFS= read -r line; do
    [ -n "$line" ] && export "${line?}"
  done <"$GITHUB_ENV"
  while IFS= read -r line; do
    [ -n "$line" ] && PATH="$line:$PATH"
  done <"$GITHUB_PATH"
  : >"$GITHUB_ENV"
  : >"$GITHUB_PATH"
}

new_runner() {
  RUNNER_TEMP="$1"
  GITHUB_OUTPUT="$RUNNER_TEMP/.github-output"
  GITHUB_ENV="$RUNNER_TEMP/.github-env"
  GITHUB_PATH="$RUNNER_TEMP/.github-path"
  : >"$GITHUB_OUTPUT"
  : >"$GITHUB_ENV"
  : >"$GITHUB_PATH"
  export RUNNER_TEMP GITHUB_OUTPUT GITHUB_ENV GITHUB_PATH
}

# Adds a settings leg's key to ci's central file.
add_leg() {
  local file=$1 leg=$2 tmp
  tmp="$file.tmp"
  case "$leg" in
    defaults) return 0 ;;
    possible) jq '.analysis = ((.analysis // {}) + {min_confidence: "possible"})' "$file" >"$tmp" ;;
    cap1) jq '.reporters = ((.reporters // {}) + {max_findings: 1})' "$file" >"$tmp" ;;
    *) die "unknown leg $leg" ;;
  esac
  mv "$tmp" "$file"
}

cmd_install_trio() {
  local dir
  [ $# -eq 1 ] || die "install-trio takes one directory"
  mkdir -p "$1"
  dir="$(cd -- "$1" && pwd)"
  PATH="$go_dir:$node_dir:/usr/bin:/bin"
  new_runner "$dir"
  export npm_config_prefix="$dir/js"
  (cd "$dir" && npm pack --silent "@cplieger/deadset-ts@${DEADSET_TS_VERSION}" >"$dir/.tarball")
  TRIO_TS_TARBALL="$dir/$(cat "$dir/.tarball")"
  mv "$TRIO_TS_TARBALL" "$dir/deadset-ts.tgz"
  rm "$dir/.tarball"
  TRIO_TS_TARBALL="$dir/deadset-ts.tgz"
  export TRIO_TS_TARBALL
  (cd "$dir" && step_install_deadset)
  apply_env
  (cd "$dir" && INSTALL_MODE=install GO=true TS=true GO_DIRS="" NPM_DIRS="" step_install_deps)
}

# An --unpublished side (the head, a pair) packs its own tarball, which the
# registry does not hold, so only the trio's integrity is checked against it.
cmd_identity() {
  local dir f integrity published name version unpublished=false
  if [ "${1:-}" = --unpublished ]; then
    unpublished=true
    shift
  fi
  [ $# -eq 1 ] || die "identity takes [--unpublished] and one directory"
  dir=$1
  for f in "$dir"/bin/*; do
    printf 'go %s\n' "$(basename -- "$f")"
    go version -m "$f" | awk '$1 == "path" || $1 == "mod" || $1 == "dep" || $1 == "=>" { $1 = $1; print "  " $0 }'
  done
  [ -f "$dir/deadset-ts.tgz" ] || die "$dir holds no deadset-ts.tgz"
  name="$(tar -xOzf "$dir/deadset-ts.tgz" package/package.json | jq -r .name)"
  version="$(tar -xOzf "$dir/deadset-ts.tgz" package/package.json | jq -r .version)"
  integrity="sha512-$(openssl dgst -sha512 -binary "$dir/deadset-ts.tgz" | base64 -w0)"
  if [ "$unpublished" = false ]; then
    published="$(npm view "$name@$version" dist.integrity)"
    [ "$integrity" = "$published" ] || die "deadset-ts.tgz integrity $integrity is not the registry's $published"
  fi
  printf 'npm %s %s %s\n' "$name" "$version" "$integrity"
}

parse_common() {
  side="" form="run-dir" root="." target="." leg="defaults" out=""
  while [ $# -gt 0 ]; do
    case "$1" in
      --side)
        side=$2
        shift 2
        ;;
      --form)
        form=$2
        shift 2
        ;;
      --root)
        root=$2
        shift 2
        ;;
      --target)
        target=$2
        shift 2
        ;;
      --leg)
        leg=$2
        shift 2
        ;;
      --out)
        out=$2
        shift 2
        ;;
      *) die "unknown argument $1" ;;
    esac
  done
  root="$(cd -- "$root" && pwd)"
  if [ "$target" != . ]; then
    target=${target#./}
    target=${target%/}
  fi
}

# Runs Resolve target in a fresh runner and adds the leg; sets out_work.
resolve() {
  runner_root="$(mktemp -d)"
  trap 'rm -rf "$runner_root"' EXIT
  new_runner "$runner_root"
  (cd "$root/$target" && TARGET="$target" step_resolve_target)
  read_outputs "$GITHUB_OUTPUT"
  : >"$GITHUB_OUTPUT"
  add_leg "$out_work/central.json" "$leg"
}

cmd_central() {
  parse_common "$@"
  resolve
  cat "$out_work/central.json"
}

# The dead code step of a side that writes the report on stdout: the report
# alone, then the command ci runs after the switch, whose text, SARIF and exit
# are the side's, laid out as step_dead_code lays out its run directory.
step_dead_code_stdout() (
  set -euo pipefail
  mkdir -p "$WORK/run"
  deadset analyze --target=. --central="$WORK/central.json" --formats=json \
    --exit-code="$EXIT_CODE" >"$WORK/run/report.json" 2>"$WORK/json.err" || true
  [ -s "$WORK/run/report.json" ] || rm -f "$WORK/run/report.json"
  rc=0
  deadset analyze --target=. --central="$WORK/central.json" --formats=text,sarif \
    --sarif="$WORK/run/report.json.sarif" --exit-code="$EXIT_CODE" || rc=$?
  printf '%s\n' "$rc" >"$WORK/analyze.exit"
  [ "$rc" -eq 0 ]
)

cmd_analyze() {
  local side_dir rc install=check step=step_dead_code
  parse_common "$@"
  case "$form" in
    run-dir) ;;
    stdout) install=check-host step=step_dead_code_stdout ;;
    *) die "unknown form $form" ;;
  esac
  case "$side" in
    "") die "analyze needs --side" ;;
    trio) side_dir=$TRIO_DIR ;;
    *) side_dir="$(cd -- "$side" && pwd)" ;;
  esac
  PATH="$side_dir/bin:$side_dir/js/bin:$go_dir:$node_dir:/usr/bin:/bin"
  export GOTOOLCHAIN=auto GOBIN="$side_dir/bin"
  resolve
  (cd "$root/$target" && TARGET="$target" WORK="$out_work" step_census)
  read_outputs "$GITHUB_OUTPUT"
  : >"$GITHUB_OUTPUT"
  if [ -n "$out" ]; then
    mkdir -p "$out"
    cp "$out_work/central.json" "$out/central.json"
    cp "$out_work/census.json" "$out/census.json" 2>/dev/null || true
    cp "$out_work/census.err" "$out/census.err"
  fi
  if [ "${out_analyze:-}" != true ]; then
    if [ -n "$out" ]; then echo no-program >"$out/exit"; fi
    return 0
  fi
  (cd "$root/$target" && INSTALL_MODE="$install" GO="$out_go" TS="$out_ts" GO_DIRS="$out_go_dirs" NPM_DIRS="$out_npm_dirs" step_install_deps) >&2
  rc=0
  (cd "$root/$target" && TARGET="$target" EXIT_CODE=on WORK="$out_work" NPM_DIRS="$out_npm_dirs" "$step") >"$out_work/text" || rc=$?
  if [ -n "$out" ]; then
    (cd "$root/$target" && deadset print-config --target=. --central="$out_work/central.json") >"$out/print-config.json" || true
    cp "$out_work/text" "$out/text"
    cp "$out_work/run/report.json" "$out/report.json" 2>/dev/null || true
    cp "$out_work/run/report.json.sarif" "$out/report.sarif" 2>/dev/null || true
    cp "$out_work/analyze.exit" "$out/exit" 2>/dev/null || echo none >"$out/exit"
    printf '%s\n' "$rc" >"$out/step.exit"
  else
    cat "$out_work/text"
  fi
  return "$rc"
}

usage() {
  cat >&2 <<'EOF'
usage: ci-steps.sh install-trio DIR
       ci-steps.sh identity [--unpublished] DIR
       ci-steps.sh central [--root R] [--target T] [--leg defaults|possible|cap1]
       ci-steps.sh analyze --side trio|DIR [--form run-dir|stdout] [--root R] [--target T] [--leg L] [--out O]
EOF
  exit 2
}

[ $# -ge 1 ] || usage
sub=$1
shift
case "$sub" in
  install-trio) cmd_install_trio "$@" ;;
  identity) cmd_identity "$@" ;;
  central) cmd_central "$@" ;;
  analyze) cmd_analyze "$@" ;;
  *) usage ;;
esac
