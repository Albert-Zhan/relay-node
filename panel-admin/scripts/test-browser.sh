#!/usr/bin/env bash
# Use an isolated database and test credentials. Optional arguments add node interop.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ "$#" != 0 && "$#" != 2 ]]; then
  echo 'Usage: bash scripts/test-browser.sh [XRAYR_BINARY XRAY_CLIENT_BINARY]' >&2
  exit 2
fi
export PANEL_TEST_BASE_URL="${PANEL_TEST_BASE_URL:-http://127.0.0.1:8080}"
./dist/panel > panel.log 2>&1 &
panel_pid=$!
cleanup() {
  status=$?
  if [[ "$status" != 0 ]]; then cat panel.log >&2; fi
  kill "$panel_pid" 2>/dev/null || true
  wait "$panel_pid" 2>/dev/null || true
  exit "$status"
}
trap cleanup EXIT
ready=0
for attempt in $(seq 1 60); do
  if ! kill -0 "$panel_pid" 2>/dev/null; then break; fi
  if curl --fail --silent --max-time 2 "$PANEL_TEST_BASE_URL/healthz" >/dev/null; then
    ready=1
    break
  fi
  sleep 1
done
if [[ "$ready" != 1 ]]; then echo 'Test panel did not become ready' >&2; exit 1; fi
npm --prefix web run test:e2e
if [[ "$#" == 2 ]]; then
  python3 scripts/reliability-interop.py --panel-url "$PANEL_TEST_BASE_URL" --xrayr "$1" --client "$2"
  python3 scripts/detection-interop.py --panel-url "$PANEL_TEST_BASE_URL" --xrayr "$1" --client "$2"
  python3 scripts/interop.py --panel-url "$PANEL_TEST_BASE_URL" --xrayr "$1" --client "$2"
fi
