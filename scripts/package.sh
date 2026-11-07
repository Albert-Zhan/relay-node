#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

export GOOS="${GOOS:-$(go env GOOS)}"
export GOARCH="${GOARCH:-$(go env GOARCH)}"
key="$GOOS-$GOARCH${GOARM:-}${GOMIPS:-}"
name="$(jq -er --arg key "$key" '.[$key].friendlyName' .github/build/friendly-filenames.json)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
binary=XrayR
if [[ "$GOOS" == windows ]]; then binary=XrayR.exe; fi
bash scripts/build.sh "$stage/$binary"
cp README.md LICENSE "$stage/"
cp release/config/config.yml.example "$stage/config.yml"
for file in dns.json route.json custom_inbound.json custom_outbound.json rulelist geoip.dat geosite.dat; do
  cp "release/config/$file" "$stage/$file"
done
# Assets come from this commit, avoiding mutable downloads during a release.
epoch="${SOURCE_DATE_EPOCH:-$(git show -s --format=%ct HEAD)}"
find "$stage" -type f -exec touch -d "@$epoch" {} +
mkdir -p dist
archive="XrayR-$name.zip"
archive_path="$(pwd)/dist/$archive"
(cd "$stage" && zip -X -q -9 "$archive_path" ./*)
(cd dist && sha256sum "$archive" > "$archive.sha256")
