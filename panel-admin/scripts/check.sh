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
go test -race -timeout 3m ./...
go build -trimpath -o dist/panel ./cmd/panel
npm --prefix web ci
npm --prefix web run build
