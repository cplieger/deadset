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
# Go names a build after a tag at its commit, and the worker takes that name too.
tag=$(git tag --points-at HEAD 'v*' | tail -n 1)
[[ -z $tag ]] || npm version --no-git-tag-version "${tag#v}"
npm pack --silent --pack-destination "$out"
npm install --prefix "$out/worker" --ignore-scripts --no-audit --no-fund "$out"/*.tgz
