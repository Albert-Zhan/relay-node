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
  # The pinned core's VLESS Vision handlers use uintptr reflection into TLS
  # connections. Keep race instrumentation, but scope the checkptr exemption
  # to those upstream handlers; this repository keeps normal pointer checks.
  CGO_ENABLED=1 go test -race \
    '-gcflags=github.com/xtls/xray-core/proxy/vless/...=-d=checkptr=0' \
    -timeout 3m ./...
fi
bash scripts/build.sh dist/XrayR
