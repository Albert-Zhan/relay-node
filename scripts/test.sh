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
core_dir="$(mktemp -d)"
trap 'rm -rf "$core_dir"' EXIT
sh scripts/xray-workspace.sh "$core_dir"
workspace="$core_dir/go.work"
GOWORK="$workspace" go vet -tags "${BUILD_TAGS:-}" ./...
GOWORK="$workspace" go test -tags "${BUILD_TAGS:-}" -timeout 3m ./...
go test -timeout 1m github.com/anytls/sing-anytls/session
if [[ "${RELAY_NODE_RACE:-1}" == 1 ]]; then
  CGO_ENABLED=1 GOWORK="$workspace" go test -tags "${BUILD_TAGS:-}" -race -timeout 3m ./...
  hy2=github.com/xtls/xray-core/transport/internet/hysteria
  cp scripts/hysteria_test.go.in "$core_dir/vendor/$hy2/relay_test.go"
  CGO_ENABLED=1 GOWORK="$workspace" go test -race -timeout 1m "$hy2"
  CGO_ENABLED=1 go test -race -timeout 1m github.com/anytls/sing-anytls/session
fi
rm -rf "$core_dir"
# Exercise the real Cobra command tree and both embedded configuration examples.
setup_dir="$(mktemp -d)"
trap 'rm -rf "$setup_dir"' EXIT
public_key="$(go run ./tools/mocklicense -keygen -key-file "$setup_dir/signing.key")"
RELAY_NODE_LICENSE_URL=http://127.0.0.1:8090 RELAY_NODE_LICENSE_PUBLIC_KEY="$public_key" bash scripts/build.sh dist/relay-node
if ./dist/relay-node x25519 -i invalid >/dev/null 2>&1; then
  echo "Invalid x25519 key returned success" >&2
  exit 1
fi
./dist/relay-node --config "$setup_dir/config.yml" init
if ./dist/relay-node --config "$setup_dir/config.yml" --check; then
  echo 'local configuration check accepted an empty LicenseCode' >&2
  exit 1
fi
./dist/relay-node init --full --output "$setup_dir/backend.yml"
for file in "$setup_dir/config.yml" "$setup_dir/backend.yml"; do
  sed -i 's/^LicenseCode: .*/LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA/' "$file"
  ./dist/relay-node --config "$file" --check
done
# Verify the optional local examples together, outside the release package.
cat >> "$setup_dir/config.yml" <<EOF_EXAMPLES

DnsConfigPath: "$PWD/dev/examples/dns.json"
RouteConfigPath: "$PWD/dev/examples/route.json"
InboundConfigPath: "$PWD/dev/examples/custom_inbound.json"
OutboundConfigPath: "$PWD/dev/examples/custom_outbound.json"
Backend:
  RuleListPath: "$PWD/dev/examples/rulelist"
EOF_EXAMPLES
./dist/relay-node --config "$setup_dir/config.yml" --check
