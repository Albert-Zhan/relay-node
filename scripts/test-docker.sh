#!/usr/bin/env bash
# Run on a Linux Docker host against a locally built image; no public panel needed.
set -euo pipefail
cd "$(dirname "$0")/.."
image="${1:-relay-node:ci}"
work="$(mktemp -d)"
export RELAY_NODE_CONFIG_DIR="$work/node" RELAY_NODE_IMAGE="$image"
export RELAY_NODE_UID=0 RELAY_NODE_GID=0
project="relay-node-test-$$"
mock_pid=''
license_pid=''
: "${RELAY_NODE_TEST_LICENSE_SERVER:?set up the dedicated test license server before building the image}"
: "${RELAY_NODE_TEST_LICENSE_KEY:?set the signing key used for the dedicated test image}"
: "${RELAY_LICENSE_TEST_MYSQL_DSN:?set a disposable MySQL database for the license service}"
: "${RELAY_LICENSE_TEST_REDIS_URL:?set a test Redis endpoint for the license service}"
export RELAY_LICENSE_MYSQL_DSN="$RELAY_LICENSE_TEST_MYSQL_DSN"
export RELAY_LICENSE_REDIS_URL="$RELAY_LICENSE_TEST_REDIS_URL"
export RELAY_LICENSE_REDIS_PREFIX="relay-license:$project"
compose=(docker compose -f docker-compose.yml -p "$project")
cleanup() {
  status=$?
  if [[ "$status" != 0 ]]; then
    "${compose[@]}" ps -a >&2 || true
    "${compose[@]}" logs --no-color --tail 100 >&2 || true
    if [[ -f "$work/mockpanel.log" ]]; then cat "$work/mockpanel.log" >&2; fi
  fi
  "${compose[@]}" down --timeout 15 >/dev/null 2>&1 || true
  if [[ -n "$mock_pid" ]]; then kill "$mock_pid" 2>/dev/null || true; wait "$mock_pid" 2>/dev/null || true; fi
  if [[ -n "$license_pid" ]]; then kill "$license_pid" 2>/dev/null || true; wait "$license_pid" 2>/dev/null || true; fi
  rm -rf "$work"
  exit "$status"
}
trap cleanup EXIT
# Keep the private state directory owned by the host test user. The root
# container writes 0600 SQLite files; host ownership permits cleanup afterward.
mkdir -p "$RELAY_NODE_CONFIG_DIR/data"
chmod 700 "$RELAY_NODE_CONFIG_DIR/data"
"${compose[@]}" config --quiet
docker compose -f release/compose.yml config --quiet
docker run --rm "$image" version
"${compose[@]}" run --rm --no-deps relay-node init
if "${compose[@]}" run --rm --no-deps relay-node init; then
  echo 'init overwrote an existing configuration' >&2
  exit 1
fi
"$RELAY_NODE_TEST_LICENSE_SERVER" migrate
license_line="$("$RELAY_NODE_TEST_LICENSE_SERVER" issue -panel-ip 127.0.0.1 -expires "$(date -u -d '+30 minutes' +%Y-%m-%dT%H:%M:%SZ)" | sed -n 's/^LicenseCode=/LicenseCode: /p')"
[[ -n "$license_line" ]]
"$RELAY_NODE_TEST_LICENSE_SERVER" serve -listen 127.0.0.1:19896 -key-file "$RELAY_NODE_TEST_LICENSE_KEY" >"$work/license.log" 2>&1 &
license_pid=$!
for attempt in $(seq 1 20); do
  if curl --fail --silent http://127.0.0.1:19896/healthz >/dev/null; then break; fi
  if [[ "$attempt" == 20 ]] || ! kill -0 "$license_pid" 2>/dev/null; then cat "$work/license.log"; exit 1; fi
  sleep 1
done
printf '%s\n' "$license_line" | "${compose[@]}" run --rm -T --no-deps --entrypoint sh relay-node -c 'sed -i "s/^LicenseCode: .*//" /etc/relay-node/config.yml; cat >> /etc/relay-node/config.yml'
"${compose[@]}" run --rm --no-deps relay-node --check
if "${compose[@]}" run --rm --no-deps --entrypoint sh relay-node -c 'touch /usr/local/must-not-write'; then
  echo 'container root filesystem was writable' >&2
  exit 1
fi
# The test panel exposes loopback-only SSPanel endpoints. Host networking lets the
# container reach that panel and bind the dynamically configured proxy port.
go build -o "$work/mockpanel" ./tools/mockpanel
"$work/mockpanel" -listen 127.0.0.1:19897 -port 18086 >"$work/mockpanel.log" 2>&1 &
mock_pid=$!
ready=0
for attempt in $(seq 1 60); do
  if curl --fail --silent http://127.0.0.1:19897/healthz >/dev/null; then ready=1; break; fi
  sleep 1
done
if [[ "$ready" != 1 ]]; then cat "$work/mockpanel.log"; exit 1; fi
{ printf '%s\n' "$license_line"; cat <<'YAML'
ApiHost: http://127.0.0.1:19897
ApiKey: dev-token
NodeID: 1
Backend:
  ListenIP: 127.0.0.1
  UpdatePeriodic: 1
YAML
} | "${compose[@]}" run --rm -T --no-deps --entrypoint sh relay-node -c 'cat > /etc/relay-node/config.yml'
"${compose[@]}" up -d --no-build --pull never
python3 - <<'PY'
import socket,time
for _ in range(60):
    try:
        with socket.create_connection(('127.0.0.1',18086),timeout=.5):
            break
    except OSError:
        time.sleep(.5)
else:
    raise SystemExit('container failed to open the panel-specified listener')
PY
container="$("${compose[@]}" ps -q relay-node)"
docker inspect "$container" > "$work/container.json"
python3 - "$work/container.json" <<'PY'
import json,sys
with open(sys.argv[1]) as f: container=json.load(f)[0]
assert container['State']['Running']
assert container['HostConfig']['ReadonlyRootfs']
assert 'ALL' in container['HostConfig']['CapDrop']
assert container['HostConfig']['NetworkMode']=='host'
PY
"${compose[@]}" stop --timeout 90
[[ "$(docker inspect -f '{{.State.ExitCode}}' "$container")" == 0 ]]
echo 'Docker: initialization, overwrite protection, local validation, volume permissions, read-only root, panel discovery and graceful shutdown passed.'
