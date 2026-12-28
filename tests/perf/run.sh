#!/usr/bin/env bash
# Measures the cells of <cells.json> with the build in PERF_BUILD and writes
# <out>/results.json. The measured target is this repository, and a run reads
# only modules and packages that are installed.
# Usage: PERF_BUILD=<build.sh out> run.sh <cells.json> <out>
set -euo pipefail
cells=$(realpath "${1:?cells.json}")
out=$(realpath "${2:?out directory}")
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
go mod download
npm ci --prefix internal/frontends/js/npm --ignore-scripts --no-audit --no-fund
PATH="${PERF_BUILD:?the directory build.sh wrote}:$PERF_BUILD/worker/node_modules/.bin:$PATH"
export PATH
python3 tests/perf/measure.py "$cells" "$out/results.json"
