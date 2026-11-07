#!/usr/bin/env bash
# Validate future repository workflows in their own root, including local calls.
set -euo pipefail
cd "$(dirname "$0")/.."
validator="$(command -v "${ACTIONLINT:-actionlint}")"
snapshot="$(mktemp -d)"
trap 'rm -rf "$snapshot"' EXIT
git init --quiet "$snapshot"
mkdir -p "$snapshot/.github"
cp -R .github/workflows "$snapshot/.github/"
cd "$snapshot"
"$validator" -shellcheck='' -pyflakes=''
