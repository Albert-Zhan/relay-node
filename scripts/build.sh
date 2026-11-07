#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

output="${1:-dist/XrayR}"
version="${VERSION:-dev}"
commit="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || printf unknown)}"
epoch="${SOURCE_DATE_EPOCH:-$(git show -s --format=%ct HEAD 2>/dev/null || printf 0)}"
built="${BUILD_TIME:-$(date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ)}"
mkdir -p "$(dirname "$output")"
CGO_ENABLED="${CGO_ENABLED:-0}" go build -trimpath -buildvcs=false \
  -ldflags "-s -w -buildid= -X github.com/XrayR-project/XrayR/cmd.version=$version -X github.com/XrayR-project/XrayR/cmd.commit=$commit -X github.com/XrayR-project/XrayR/cmd.buildTime=$built" \
  -o "$output" .
