#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
unformatted="$(gofmt -l cmd internal scripts/testtls)"
if [[ -n "$unformatted" ]]; then
  printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
  exit 1
fi
go mod tidy -diff
go vet ./...
go test -race -timeout 10m ./...
go build -trimpath -o dist/panel ./cmd/panel
# Exercise the compiled CLI. The generated file is private and check is offline.
cli_dir="$(mktemp -d)"
trap 'rm -rf "$cli_dir"' EXIT
./dist/panel --help >/dev/null
./dist/panel serve --help >/dev/null
./dist/panel version
./dist/panel --version
./dist/panel init-env --output "$cli_dir/panel.env"
./dist/panel config check --config "$cli_dir/panel.env"
if ./dist/panel config check --config "$cli_dir/missing.env" >"$cli_dir/error" 2>&1; then
  echo 'Explicit missing configuration was accepted' >&2
  exit 1
fi
npm --prefix web ci
npm --prefix web run build
