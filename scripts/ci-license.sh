#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${GITHUB_ENV:?run this on a CI runner}"
fixture="$(mktemp -d "${RUNNER_TEMP:-/tmp}/relay-license.XXXXXX")"
go build -o "$fixture/server" ./tools/mocklicense
key="$fixture/signing.key"
public="$("$fixture/server" -keygen -key-file "$key")"
{
  printf 'RELAY_NODE_LICENSE_URL=http://127.0.0.1:19896\n'
  printf 'RELAY_NODE_LICENSE_PUBLIC_KEY=%s\n' "$public"
  printf 'RELAY_NODE_TEST_LICENSE_SERVER=%s\n' "$fixture/server"
  printf 'RELAY_NODE_TEST_LICENSE_KEY=%s\n' "$key"
} >> "$GITHUB_ENV"
