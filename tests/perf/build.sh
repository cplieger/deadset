#!/usr/bin/env bash
# Builds what run.sh measures into <out>: the host and the worker of one
# commit, since a host starts only the worker of its own build.
# Usage: build.sh <out>
set -euo pipefail
out=$(cd "${1:?out directory}" && pwd)
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
go build -buildvcs=true -o "$out/deadset" ./cmd/deadset
cd internal/frontends/js/npm
npm ci --no-audit --no-fund
npm pack --silent --pack-destination "$out"
npm install --prefix "$out/worker" --ignore-scripts --no-audit --no-fund "$out"/*.tgz
