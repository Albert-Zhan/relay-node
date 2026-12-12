#!/usr/bin/env bash
# Build in a clean checkout of the same revision as the release binaries.
set -euo pipefail
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
git archive --prefix=relay-node/ HEAD | tar -xf - -C "$work"
(cd "$work/relay-node" && go mod vendor)
mkdir -p dist
archive=relay-node-source.tar.gz
tar -czf "dist/$archive" -C "$work" relay-node
(cd dist && sha256sum "$archive" > "$archive.sha256")
