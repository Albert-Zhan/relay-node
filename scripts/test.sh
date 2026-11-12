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
go -C license-server mod tidy -diff
go -C license-server vet ./...
go -C license-server test -timeout 3m ./...
# Exercise the real Cobra command tree and both embedded configuration examples.
setup_dir="$(mktemp -d)"
trap 'rm -rf "$setup_dir"' EXIT
public_key="$(go -C license-server run . keygen -key-file "$setup_dir/signing.key")"
RELAY_NODE_LICENSE_URL=http://127.0.0.1:8090 RELAY_NODE_LICENSE_PUBLIC_KEY="$public_key" bash scripts/build.sh dist/relay-node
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
