#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

output="${1:-dist/relay-node}"
version="${VERSION:-dev}"
commit="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || printf unknown)}"
epoch="${SOURCE_DATE_EPOCH:-$(git show -s --format=%ct HEAD 2>/dev/null || printf 0)}"
built="${BUILD_TIME:-$(date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ)}"
: "${RELAY_NODE_LICENSE_URL:?set the license service HTTPS origin}"
: "${RELAY_NODE_LICENSE_PUBLIC_KEY:?set the license service Ed25519 public key}"
license_origin_pattern='^https?://([a-zA-Z0-9._-]+|\[[0-9a-fA-F:]+\])(:[0-9]+)?/?$'
if [[ ! "$RELAY_NODE_LICENSE_URL" =~ $license_origin_pattern || ! "$RELAY_NODE_LICENSE_PUBLIC_KEY" =~ ^[a-zA-Z0-9_-]{43}$ ]]; then
  echo 'Invalid license service origin or public key' >&2
  exit 1
fi
mkdir -p "$(dirname "$output")"
core_dir="$(mktemp -d)"
trap 'rm -rf "$core_dir"' EXIT
sh scripts/xray-workspace.sh "$core_dir"
GOWORK="$core_dir/go.work" CGO_ENABLED="${CGO_ENABLED:-0}" go build -trimpath -buildvcs=false \
  -tags "${BUILD_TAGS:-}" \
  -ldflags "-s -w -buildid= -X github.com/Albert-Zhan/relay-node/cmd.version=$version -X github.com/Albert-Zhan/relay-node/cmd.commit=$commit -X github.com/Albert-Zhan/relay-node/cmd.buildTime=$built -X github.com/Albert-Zhan/relay-node/internal/license.BuildURL=$RELAY_NODE_LICENSE_URL -X github.com/Albert-Zhan/relay-node/internal/license.BuildPublicKey=$RELAY_NODE_LICENSE_PUBLIC_KEY" \
  -o "$output" .
