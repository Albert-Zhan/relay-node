#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

export GOOS="${GOOS:-$(go env GOOS)}"
export GOARCH="${GOARCH:-$(go env GOARCH)}"
key="$GOOS-$GOARCH"
if [[ "$GOARCH" == arm ]]; then key+="${GOARM:-7}"; fi
name="$(jq -er --arg key "$key" '.[$key].friendlyName' scripts/release-targets.json)"
stage="$(mktemp -d)"
archive_work="$(mktemp -d)"
trap 'rm -rf "$stage" "$archive_work"' EXIT
binary=relay-node
if [[ "$GOOS" == windows ]]; then binary=relay-node.exe; fi
bash scripts/build.sh "$stage/$binary"
cp README.md README-en.md LICENSE "$stage/"
cp -R docs security "$stage/"
cp -R licenses "$stage/"
mkdir -p "$stage/release/config"
cp release/relay-node.service release/compose.yml "$stage/release/"
cp release/config/*.yml.example "$stage/release/config/"
cp release/config/config.yml.example "$stage/config.yml"
# Managed routing fetches digest-pinned assets. Offline deployments may
# explicitly include the repository snapshots without enabling local rules.
if [[ "${INCLUDE_OFFLINE_GEO:-0}" == 1 ]]; then
  cp release/config/{geoip,geosite}.dat "$stage/"
fi
# Assets come from this commit, avoiding mutable downloads during a release.
epoch="${SOURCE_DATE_EPOCH:-$(git show -s --format=%ct HEAD)}"
find "$stage" -exec touch -d "@$epoch" {} +
mkdir -p dist
archive="relay-node-$name.zip"
archive_path="$(pwd)/dist/$archive"
(cd "$stage" && zip -X -q -9 -r "$archive_work/$archive" ./*)
mv "$archive_work/$archive" "$archive_path"
(cd dist && sha256sum "$archive" > "$archive.sha256")
