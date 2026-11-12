#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

export GOOS="${GOOS:-$(go env GOOS)}"
export GOARCH="${GOARCH:-$(go env GOARCH)}"
key="$GOOS-$GOARCH${GOARM:-}${GOMIPS:-}"
name="$(jq -er --arg key "$key" '.[$key].friendlyName' scripts/release-targets.json)"
stage="$(mktemp -d)"
archive_work="$(mktemp -d)"
trap 'rm -rf "$stage" "$archive_work"' EXIT
binary=relay-node
if [[ "$GOOS" == windows ]]; then binary=relay-node.exe; fi
bash scripts/build.sh "$stage/$binary"
cp README.md README-en.md LICENSE "$stage/"
cp -R docs security "$stage/"
mkdir -p "$stage/release/config" "$stage/license-server"
cp license-server/README.md "$stage/license-server/"
cp release/relay-node.service release/compose.yml "$stage/release/"
cp release/config/*.yml.example "$stage/release/config/"
cp release/config/config.yml.example "$stage/config.yml"
for file in dns.json route.json custom_inbound.json custom_outbound.json rulelist geoip.dat geosite.dat; do
  cp "release/config/$file" "$stage/$file"
done
# Assets come from this commit, avoiding mutable downloads during a release.
epoch="${SOURCE_DATE_EPOCH:-$(git show -s --format=%ct HEAD)}"
find "$stage" -exec touch -d "@$epoch" {} +
mkdir -p dist
archive="relay-node-$name.zip"
archive_path="$(pwd)/dist/$archive"
(cd "$stage" && zip -X -q -9 -r "$archive_work/$archive" ./*)
mv "$archive_work/$archive" "$archive_path"
(cd dist && sha256sum "$archive" > "$archive.sha256")
