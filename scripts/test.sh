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
go vet ./...
go test -timeout 3m ./...
if [[ "${XRAYR_RACE:-1}" == 1 ]]; then
  CGO_ENABLED=1 go test -race -timeout 3m ./...
fi
bash scripts/build.sh dist/XrayR
