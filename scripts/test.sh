#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

mapfile -d '' files < <(git ls-files -z --cached --others --exclude-standard '*.go')
unformatted="$(gofmt -l "${files[@]}")"
if [[ -n "$unformatted" ]]; then
  printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
  exit 1
fi
go mod download
go mod tidy -diff
go vet ./...
go test -timeout 3m ./...
if [[ "${RELAY_NODE_RACE:-1}" == 1 ]]; then
  CGO_ENABLED=1 go test -race -timeout 3m ./...
fi
bash scripts/build.sh dist/relay-node
# Exercise the real Cobra command tree and both embedded configuration examples.
setup_dir="$(mktemp -d)"
trap 'rm -rf "$setup_dir"' EXIT
./dist/relay-node --config "$setup_dir/config.yml" init
./dist/relay-node --config "$setup_dir/config.yml" --check
./dist/relay-node init --full --output "$setup_dir/backend.yml"
./dist/relay-node --config "$setup_dir/backend.yml" --check
